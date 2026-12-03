package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	reviewbench "github.com/ricardov03/code-forge/native/bench/review"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/pkgroot"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/session"
	"github.com/ricardov03/code-forge/native/state"
)

const benchReviewUsage = "usage: code-forge bench review [--cases <dir>] [--models <a,b>] [--run <id>] [--drafts] [--json]\n"

var benchReviewHunks = regexp.MustCompile(`(?m)^(@@ -[0-9,]+ \+[0-9,]+ @@)`)

func init() {
	benchSubs["review"] = runBenchReview
	helpCommands = append(helpCommands, helpEntry{name: "bench review", summary: "Measure reviewer precision, recall, cost and latency", options: []helpOption{{"--drafts", "List unscored current and legacy drafts"}, {"--cases <dir>", "Frozen reviewer corpus directory"}, {"--models <a,b>", "Filter configured reviewer models"}, helpRunOption, helpJSONOption}})
	helpRefs["bench review"] = helpRef{when: "Compare configured reviewer routes on frozen cases.", examples: []helpRefExample{helpRefEx("none", "bench review --help")}, related: []string{"bench", "review"}, flags: map[string]string{"--drafts": "List unscored drafts; --run filters their source run", "--cases": "Frozen reviewer corpus directory", "--models": "Comma-separated configured model names"}, noJSONRun: "A full run calls real reviewer CLIs; use fake CLIs for offline tests."}
}
func benchReviewError(err error) int { fmt.Fprintln(safeStderr, "bench review:", err); return 1 }
func runBenchReview(args []string) int {
	p, bad := cliParseFlags(args, cliSpec{values: []string{"cases", "models", "run"}, booleans: []string{"json", "help", "drafts"}})
	if bad != "" || len(p.positionals) > 0 {
		fmt.Fprint(safeStderr, benchReviewUsage)
		return 2
	}
	if p.booleans["help"] {
		fmt.Fprint(safeStdout, benchReviewUsage)
		return 0
	}
	cwd, err := os.Getwd()
	if err != nil {
		return benchReviewError(err)
	}
	root := config.ProjectRootFor(cwd)
	if p.booleans["drafts"] {
		if p.values["cases"] != "" || p.values["models"] != "" {
			return benchReviewError(fmt.Errorf("--drafts cannot be combined with --cases or --models"))
		}
		drafts, err := reviewbench.LoadDrafts(root, p.values["run"])
		if err != nil {
			return benchReviewError(err)
		}
		if p.booleans["json"] {
			return benchReviewJSON(struct {
				Drafts []reviewbench.Draft `json:"drafts"`
			}{drafts})
		}
		for _, draft := range drafts {
			fmt.Fprintf(safeStdout, "%s %s %s %s\n", draft.Run, draft.Block, draft.File, draft.Template.ID)
		}
		return 0
	}
	cfg, err := config.Load(root)
	if err != nil {
		return benchReviewError(err)
	}
	routes, err := reviewbench.Models(reviewbench.Routes(cfg), p.values["models"])
	if err != nil {
		return benchReviewError(err)
	}
	if len(routes) == 0 {
		return benchReviewError(fmt.Errorf("no configured reviewer routes"))
	}
	dir := p.values["cases"]
	if dir == "" {
		dir = filepath.Join(root, "bench", "review")
		if _, err = os.Stat(filepath.Join(dir, "cases.json")); err != nil {
			if installed, e := pkgroot.Root(); e == nil {
				dir = filepath.Join(installed, "bench", "review")
			}
		}
	}
	cases, err := reviewbench.Load(dir)
	if err != nil {
		return benchReviewError(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "cases.json"))
	if err != nil {
		return benchReviewError(err)
	}
	digest := sha256.Sum256(raw)
	corpusSHA := hex.EncodeToString(digest[:])
	home, err := os.UserHomeDir()
	if err != nil {
		return benchReviewError(err)
	}
	runID := p.values["run"]
	ownRun := runID == ""
	project, _ := cfg["project"].(map[string]any)
	slug, _ := project["slug"].(string)
	if ownRun {
		runID = fmt.Sprintf("bench-review-%d", time.Now().UnixNano())
		record := ledger.Object{{Key: "run_id", Value: runID}, {Key: "project", Value: slug}, {Key: "workspace", Value: root}, {Key: "status", Value: "active"}, {Key: "config_snapshot", Value: cfg}, {Key: "started_at", Value: time.Now().UTC().Format(time.RFC3339Nano)}}
		if err = runCreateLocked(home, runID, record, nil, true); err != nil {
			return benchReviewError(err)
		}
		defer func() {
			_ = state.UpdateRun(home, runID, func(r *ledger.Object) error {
				r.Set("status", "ended")
				r.Set("ended_at", time.Now().UTC().Format(time.RFC3339Nano))
				return nil
			})
		}()
	} else {
		record, e := state.ReadRun(home, runID)
		if e != nil {
			return benchReviewError(e)
		}
		if record.Get("workspace") != root || record.Get("project") != slug {
			return benchReviewError(fmt.Errorf("run belongs to another workspace or project"))
		}
	}
	scratch, err := os.MkdirTemp("", "code-forge-bench-review-")
	if err != nil {
		return benchReviewError(err)
	}
	defer os.RemoveAll(scratch)
	write := func(row ledger.Object) error { _, e := state.WriteSigned(home, runID, row); return e }
	metrics := reviewbench.Run(cases, routes, func(route reviewbench.Route, c reviewbench.Case) (reviewbench.Response, error) {
		return benchReviewCase(cfg, route, c, scratch, runID, slug, write)
	})
	for _, m := range metrics {
		raw, e := json.Marshal(m)
		if e != nil {
			return benchReviewError(e)
		}
		row, e := ledger.DecodeObject(raw)
		if e != nil {
			return benchReviewError(e)
		}
		row.Set("event", "bench.review")
		row.Set("corpus_sha256", corpusSHA)
		if e = write(row); e != nil {
			return benchReviewError(e)
		}
	}
	if p.booleans["json"] {
		return benchReviewJSON(struct {
			Version      int                   `json:"version"`
			Run          string                `json:"run"`
			CorpusSHA256 string                `json:"corpus_sha256"`
			Routes       []reviewbench.Metrics `json:"routes"`
		}{1, runID, corpusSHA, metrics})
	}
	fmt.Fprintln(safeStdout, "route precision recall f1 usd median_s unavailable")
	for _, m := range metrics {
		fmt.Fprintf(safeStdout, "%s %s %s %s %s %s %d\n", m.Route.Key(), reviewbench.FormatMetric(m.Precision), reviewbench.FormatMetric(m.Recall), reviewbench.FormatMetric(m.F1), reviewbench.FormatMetric(m.USD), reviewbench.FormatMetric(m.MedianS), m.Unavailable)
	}
	return 0
}
func benchReviewJSON(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return benchReviewError(err)
	}
	fmt.Fprintln(safeStdout, string(b))
	return 0
}
func benchReviewCase(cfg map[string]any, route reviewbench.Route, c reviewbench.Case, scratch, runID, slug string, write func(ledger.Object) error) (reviewbench.Response, error) {
	one := map[string]any{}
	for k, v := range cfg {
		one[k] = v
	}
	level := map[string]any{"provider": route.Provider, "model": route.Model}
	if route.Effort != "" {
		level["effort"] = route.Effort
	}
	one["levels"] = map[string]any{route.Level: level}
	packet := reviewbench.Packet(c)
	file, err := os.CreateTemp(scratch, "packet-*.md")
	if err != nil {
		return reviewbench.Response{}, err
	}
	path := file.Name()
	defer os.Remove(path)
	if _, err = file.WriteString(packet); err != nil {
		_ = file.Close()
		return reviewbench.Response{}, err
	}
	if err = file.Close(); err != nil {
		return reviewbench.Response{}, err
	}
	usd := 0.0
	knownUSD := true
	sawSession := false
	rows := func(row ledger.Object) error {
		if row.Get("event") == "session" {
			sawSession = true
			if n, ok := row.Get("usd").(float64); ok {
				usd += n
			} else {
				knownUSD = false
			}
		}
		return write(row)
	}
	spawn := session.ReviewSpawn(session.Opts{Cfg: one, Run: &runID, Slug: slug, RunRoot: scratch, TimeoutMs: 300000}, session.Deps{WriteRow: rows, Stderr: safeStderr})
	start := time.Now()
	res, err := spawn(review.SpawnOpts{Cfg: one, Level: route.Level, Role: "reviewer", PromptPath: path, RowExtra: ledger.Object{{Key: "bench_case", Value: c.ID}}})
	response := reviewbench.Response{Seconds: time.Since(start).Seconds()}
	if knownUSD && sawSession {
		response.USD = &usd
	}
	if err != nil {
		return response, err
	}
	headers := []string{}
	for _, m := range benchReviewHunks.FindAllStringSubmatch(c.Diff, -1) {
		headers = append(headers, m[1])
	}
	verdict := review.ValidateReview(res, headers, review.MinTokensOut(one))
	if !verdict.OK {
		response.Reason = verdict.Reason + ": " + verdict.Detail
		return response, nil
	}
	response.Available = true
	findings, _ := verdict.Review.Get("findings").([]any)
	for _, v := range findings {
		f, _ := v.(ledger.Object)
		if f.Get("severity") == "nit" {
			continue
		}
		name, _ := f.Get("file").(string)
		from, _ := f.Get("line_start").(float64)
		to, _ := f.Get("line_end").(float64)
		response.Findings = append(response.Findings, reviewbench.Reported{File: strings.TrimPrefix(name, "./"), LineStart: int(from), LineEnd: int(to)})
	}
	return response, nil
}
