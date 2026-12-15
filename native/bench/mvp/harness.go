package mvp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/sensitivepaths"
)

// Options selects a trusted driver executable, never a shell command. The driver
// adapts an unattended workflow (including /code-forge mvp) to the JSON protocol.
type Options struct {
	Corpus, ID, Driver string
	Timeout            time.Duration
}

// Request is sent on stdin, with the new project as cwd. Hidden bytes never enter it.
type Request struct {
	SchemaVersion         int      `json:"schema_version"`
	ID                    string   `json:"id"`
	ProjectDir            string   `json:"project_dir"`
	BriefFile             string   `json:"brief_file"`
	ReadDeny              []string `json:"read_deny"`
	ClaudeDisallowedTools []string `json:"claude_disallowed_tools"`
	DeadlineUTC           string   `json:"deadline_utc"`
}

// DriverReport is trusted telemetry from the adapter, not the model's final answer.
// Null/missing values are rejected rather than recorded as zero measurements.
type DriverReport struct {
	SchemaVersion      int      `json:"schema_version"`
	USD                *float64 `json:"usd"`
	FixRounds          *int     `json:"fix_rounds"`
	OwnerInterventions *int     `json:"owner_interventions"`
	AuditComplete      bool     `json:"audit_complete"`
	Transcript         string   `json:"transcript"`
}

// Result never includes suite diagnostics that could be fed back to the coder.
type Result struct {
	ID                 string   `json:"id"`
	StartedAt          string   `json:"started_at"`
	BriefSHA256        string   `json:"brief_sha256"`
	SuiteSHA256        string   `json:"suite_sha256"`
	DriverSHA256       string   `json:"driver_sha256"`
	TranscriptSHA256   string   `json:"transcript_sha256"`
	WallSeconds        float64  `json:"wall_seconds"`
	USD                *float64 `json:"usd"`
	FixRounds          *int     `json:"fix_rounds"`
	OwnerInterventions *int     `json:"owner_interventions"`
	FirstPass          bool     `json:"first_pass"`
	Outcome            string   `json:"outcome"`
	Reason             string   `json:"reason,omitempty"`
}

type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 8<<20 {
		return 0, fmt.Errorf("benchmark output exceeds 8 MiB")
	}
	return b.Buffer.Write(p)
}

func cleanEnv() []string {
	overrides := map[string]string{"GOTOOLCHAIN": "local", "GOWORK": "off", "GOPROXY": "off", "GOSUMDB": "off", "GOFLAGS": "-trimpath", "GOMAXPROCS": "4", "CGO_ENABLED": "0", "GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1"}
	env := []string{}
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if _, ok := overrides[k]; !ok && k != "CODE_FORGE_RUN_ID" {
			env = append(env, e)
		}
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

func driverEnv() []string {
	env := []string{}
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "CODE_FORGE_RUN_ID=") {
			env = append(env, entry)
		}
	}
	return env
}

var (
	mvpGroupCleanupKill    = syscall.Kill
	mvpGroupCleanupTimeout = 5 * time.Second
	mvpGroupCleanupNow     = time.Now
	mvpGroupCleanupSleep   = time.Sleep
)

func command(ctx context.Context, dir string, argv []string, stdin []byte, env []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		e := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if e == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return e
	}
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.WaitDelay = 2 * time.Second
	var out, stderr limitedBuffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("command failed: %w", err)
	}
	// Dispose of descendants even after an otherwise successful parent exit.
	// This group was created by this call; never signal a discovered/reused PID.
	err := cmd.Wait()
	cleanupErr := mvpGroupCleanupKill(-cmd.Process.Pid, syscall.SIGKILL)
	// EPERM can be transient while group members finish exiting. Never
	// treat a persistent permission failure as successful cleanup.
	deadline := mvpGroupCleanupNow().Add(mvpGroupCleanupTimeout)
	for cleanupErr == syscall.EPERM {
		remaining := deadline.Sub(mvpGroupCleanupNow())
		if remaining <= 0 {
			break
		}
		mvpGroupCleanupSleep(min(10*time.Millisecond, remaining))
		cleanupErr = mvpGroupCleanupKill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if cleanupErr != nil && cleanupErr != syscall.ESRCH {
		return nil, fmt.Errorf("process group cleanup failed: %w", cleanupErr)
	}
	if err != nil {
		return nil, fmt.Errorf("command failed: %w", err)
	}
	return out.Bytes(), nil
}

// Run measures one attempt. Invalid frozen inputs fail before invoking the
// driver. Runtime failures are results, so release records retain unsuccessful runs.
func Run(ctx context.Context, o Options) (r Result, err error) {
	if err = ctx.Err(); err != nil {
		return r, err
	}
	if o.Timeout <= 0 || o.Timeout > 48*time.Hour {
		return r, fmt.Errorf("timeout must be positive and at most 48h")
	}
	f, err := load(o.Corpus, o.ID)
	if err != nil {
		return r, err
	}
	driver, err := exec.LookPath(o.Driver)
	if err != nil {
		return r, err
	}
	driver, err = filepath.Abs(driver)
	if err != nil {
		return r, err
	}
	driverBytes, err := os.ReadFile(driver)
	if err != nil {
		return r, err
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		return r, err
	}
	goBin, err = filepath.Abs(goBin)
	if err != nil {
		return r, err
	}
	root, err := os.MkdirTemp("", "code-forge-bench-mvp-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(root)
	project := filepath.Join(root, "project")
	hidden := filepath.Join(os.TempDir(), "code-forge-bench-mvp-eval-*")
	if err = os.Mkdir(project, 0700); err != nil {
		return r, err
	}
	deny := readPolicy(o.Corpus, hidden)
	if _, err = installPolicy(project, deny); err != nil {
		return r, err
	}
	briefFile := filepath.Join(project, "BRIEF.md")
	if err = os.WriteFile(briefFile, f.brief, 0600); err != nil {
		return r, err
	}
	driverCtx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	deadline, _ := driverCtx.Deadline()
	q := Request{1, o.ID, project, briefFile, deny, sensitivepaths.ClaudeRules(deny), deadline.UTC().Format(time.RFC3339Nano)}
	input, err := json.Marshal(q)
	if err != nil {
		return r, err
	}
	started := time.Now()
	r = Result{ID: o.ID, StartedAt: started.UTC().Format(time.RFC3339Nano), BriefSHA256: f.manifest.BriefSHA256, SuiteSHA256: f.manifest.SuiteSHA256, DriverSHA256: digest(driverBytes)}
	defer func() { r.WallSeconds = time.Since(started).Seconds() }()
	data, driverErr := command(driverCtx, project, []string{driver}, input, driverEnv())
	if driverErr != nil || driverCtx.Err() != nil {
		if driverCtx.Err() != nil {
			driverErr = driverCtx.Err()
		}
		r.Outcome = "driver_error"
		r.Reason = driverErr.Error()
		return r, nil
	}
	var report DriverReport
	if err = strictJSON(data, &report); err != nil {
		r.Outcome = "void"
		r.Reason = "invalid driver telemetry"
		return r, nil
	}
	r.TranscriptSHA256 = digest([]byte(report.Transcript))
	if report.SchemaVersion != 1 || !report.AuditComplete || report.USD == nil || math.IsNaN(*report.USD) || math.IsInf(*report.USD, 0) || *report.USD < 0 || report.FixRounds == nil || *report.FixRounds < 0 || report.OwnerInterventions == nil || *report.OwnerInterventions < 0 {
		r.Outcome = "void"
		r.Reason = "incomplete or invalid driver audit/measurements"
		return r, nil
	}
	r.USD, r.FixRounds, r.OwnerInterventions = report.USD, report.FixRounds, report.OwnerInterventions
	if e := audit(report.Transcript, deny); e != nil {
		r.Outcome = "void"
		r.Reason = e.Error()
		return r, nil
	}
	if e := checkPolicy(project, deny); e != nil {
		r.Outcome = "void"
		r.Reason = "coder read-deny policy changed: " + e.Error()
		return r, nil
	}
	// Recheck source inputs after the driver. Execute the original pinned bytes,
	// never a suite that the generated project can substitute via a symlink.
	after, e := load(o.Corpus, o.ID)
	if e != nil || !bytes.Equal(after.manifestBytes, f.manifestBytes) || !bytes.Equal(after.brief, f.brief) || !bytes.Equal(after.suite, f.suite) {
		r.Outcome = "void"
		r.Reason = "frozen input changed during run"
		return r, nil
	}
	// A new private evaluation tree is chosen only after coding. Its name is
	// never passed to the driver; readPolicy denies the entire evaluation prefix.
	evaluation, e := os.MkdirTemp("", "code-forge-bench-mvp-eval-")
	if e != nil {
		r.Outcome = "void"
		r.Reason = "hidden staging unavailable"
		return r, nil
	}
	defer os.RemoveAll(evaluation)
	scoredProject := filepath.Join(evaluation, "project")
	if e = snapshot(project, scoredProject); e != nil {
		r.Outcome = "void"
		r.Reason = "unsafe or changed project snapshot: " + e.Error()
		return r, nil
	}
	source := filepath.Join(evaluation, "accept.go")
	suite := filepath.Join(evaluation, "accept")
	if e = os.WriteFile(source, f.suite, 0600); e != nil {
		r.Outcome = "void"
		r.Reason = "hidden staging could not be written"
		return r, nil
	}
	suiteCtx, suiteCancel := context.WithTimeout(ctx, 2*time.Minute)
	defer suiteCancel()
	if _, e = command(suiteCtx, evaluation, []string{goBin, "build", "-o", suite, source}, nil, cleanEnv()); e != nil {
		r.Outcome = "void"
		r.Reason = "hidden suite could not compile"
		if suiteCtx.Err() != nil {
			r.Reason = "hidden acceptance deadline exceeded"
		}
		return r, nil
	}
	if _, e = command(suiteCtx, evaluation, []string{suite, scoredProject}, nil, cleanEnv()); e != nil {
		r.Outcome = "failed"
		r.Reason = "hidden acceptance failed"
		if suiteCtx.Err() != nil {
			r.Outcome = "void"
			r.Reason = "hidden acceptance deadline exceeded"
		}
		return r, nil
	}
	r.Outcome = "passed"
	r.FirstPass = *r.FixRounds == 0
	return r, nil
}
