package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/autopilot"
	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/runstatus"
	"github.com/ricardov03/code-forge/native/state"
)

// B461: `code-forge autopilot` in Go (src/cli/autopilot.mjs). Help, usage
// errors and flag errors of every subcommand, status (no grant, or a grant
// with a stored link), stop (refusals, and a grant with a stored link) and
// start (--yes, or the no-terminal refusal) run here. B478 adds the terminal
// prompt of start, binnacle and log (autopilot_binnacle.go) and the binnacle
// files that status and stop write for a grant with no link. Ask, waive,
// round, level and approve keep their hand-over to Node with their own
// reasons, and so does a binnacle whose data Go cannot read the way Node does.
func init() { routes["autopilot"] = runAutopilot }

const autopilotUsage = "usage: code-forge autopilot start --run <id> --until <ISO-8601 with offset>|--until-done [--deadline <ISO-8601 with offset>] [--blocks <id,…>] --delegate <L2|L3> --allow <scope,…> [--deny <scope,…>] [--budget <category>=<usd>,…] [--stop-at <0..1>] [--mvp] [--target <ISO-8601 with offset>] [--yes] | status --run <id> [--json] | stop --run <id> | ask --run <id> --scope <scope> --question <text> [--options a,b,…] [--context-file <path>] [--block <id>] [--file <path>] [--finding <id>] [--speed --fastest <option>] [--json] (options for an action: waive,fix · allow,deny · L1,L2) | waive --run <id> --block <id> --file <path> --finding <id> --severity <warning|nit> --reason <text> --decision <id> | round --run <id> --block <id> --file <path> --decision <id> | level --run <id> --block <id> --plan <file> --decision <id> | approve --run <id> --key <dot.path> --value <json> --until <ISO-8601 with offset> | binnacle --run <id> [--json|--markdown] [--link <https url>] | log --run <id> [--json|--markdown] | extend --run <id> --until <ISO-8601 with offset>|--deadline <ISO-8601 with offset> [--yes] | digest --run <id> [--json] | ratify <row-id> --run <id> [--json] | revert <row-id> --run <id> [--json] | found --run <id> (--source <gate|land|coder|flaky|handover|review|speed> --title <text> --evidence <text>|--evidence-file <path> [--label <label,…>] [--severity <normal|customer-breaking>] [--fingerprint <key>] | --report <file> | --list) [--from <block>] [--json] | step --run <id> --step <land|gate|coder|ci-wait> --ms <n> [--block <id>] [--json]\n"

const autopilotApproveNoYes = "autopilot approve: --yes is not accepted — only the owner approves a limit change, at a terminal; a flag could be passed by the orchestrator or a script, so approve always asks"

// autopilotSubUsage is SUB_USAGE: one usage line per subcommand.
var autopilotSubUsage = func() map[string]string {
	out := map[string]string{}
	body := strings.TrimPrefix(strings.TrimRight(autopilotUsage, "\n"), "usage: code-forge autopilot ")
	for _, line := range strings.Split(body, " | ") {
		word, _, _ := strings.Cut(line, " ")
		out[word] = "usage: code-forge autopilot " + line + "\n"
	}
	return out
}()

var autopilotSubs = []string{"start", "status", "stop", "ask", "waive", "round", "level", "approve", "binnacle", "log", "extend", "digest", "ratify", "revert", "found", "step"}

var autopilotSpecs = map[string][2][]string{
	"start":    {{"run", "until", "deadline", "target", "blocks", "delegate", "allow", "deny", "budget", "stop-at"}, {"yes", "until-done", "mvp"}},
	"status":   {{"run"}, {"json"}},
	"stop":     {{"run"}, nil},
	"ask":      {{"run", "scope", "question", "options", "context-file", "block", "file", "finding", "fastest"}, {"json", "speed"}},
	"waive":    {{"run", "block", "file", "finding", "severity", "reason", "decision"}, nil},
	"round":    {{"run", "block", "file", "decision"}, nil},
	"level":    {{"run", "block", "plan", "decision"}, nil},
	"approve":  {{"run", "key", "value", "until"}, nil},
	"binnacle": {{"run", "link"}, {"json", "markdown"}},
	"log":      {{"run"}, {"json", "markdown"}},
	"extend":   {{"run", "until", "deadline"}, {"yes"}},
	"found":    {{"run", "source", "title", "evidence", "evidence-file", "label", "fingerprint", "report", "from", "severity"}, {"list", "json"}},
	"step":     {{"run", "step", "ms", "block"}, {"json"}},
}

// Seams for tests: the clock, the terminal probe and the grant id.
var (
	autopilotNow   = time.Now
	autopilotIsTTY = stdinIsTerminal
	// autopilotPromptable: both descriptors are terminals (humanask renders there).
	autopilotPromptable = humanask.Available
	autopilotConfirm    = humanask.Confirm
	// autopilotConfirmPiped: stdin is a terminal, stdout is not (B681);
	// clack still asks on stdout and reads the keys from stdin.
	autopilotConfirmPiped = humanask.ConfirmPiped
	autopilotGrantID      = func() (string, error) {
		b := make([]byte, 4)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		return "ap-" + hex.EncodeToString(b), nil
	}
)

type autopilotFlags struct {
	values map[string]string
	bools  map[string]bool
}

// autopilotParse is parseFlags (src/state/cli-args.mjs) with the subcommand's
// spec, then the positional and --run checks of runAutopilot.
func autopilotParse(sub string, args []string) (autopilotFlags, error) {
	spec := autopilotSpecs[sub]
	f := autopilotFlags{values: map[string]string{}, bools: map[string]bool{}}
	positionals := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			positionals = append(positionals, arg)
			continue
		}
		name, inline, hasInline := strings.Cut(arg[2:], "=")
		boolean := slices.Contains(spec[1], name)
		if !boolean && !slices.Contains(spec[0], name) {
			quoted, _ := ledger.Stringify(arg, false)
			return f, &runFail{"unknown flag " + string(quoted), true}
		}
		if _, seen := f.values[name]; seen || f.bools[name] {
			return f, &runFail{"--" + name + " given more than once", true}
		}
		switch {
		case boolean:
			if hasInline {
				return f, &runFail{"--" + name + " takes no value", true}
			}
			f.bools[name] = true
		case hasInline:
			if inline == "" {
				return f, &runFail{"--" + name + " needs a value", true}
			}
			f.values[name] = inline
		default:
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				return f, &runFail{"--" + name + " needs a value", true}
			}
			f.values[name] = args[i+1]
			i++
		}
	}
	if len(positionals) > 0 {
		quoted, _ := ledger.Stringify(positionals[0], false)
		return f, &runFail{"unexpected argument " + string(quoted), true}
	}
	if _, ok := f.values["run"]; !ok {
		return f, &runFail{"autopilot " + sub + " needs --run <id>", true}
	}
	return f, nil
}

func autopilotHandover(args []string, reason handoverReason) int {
	return refuseUnported(append([]string{"autopilot"}, args...), reason)
}

func runAutopilot(args []string) int {
	help := func(s string) bool { return s == "--help" || s == "-h" }
	// The Node router answers help before breadcrumbs and handlers.
	if len(args) > 0 && help(args[0]) {
		fmt.Fprint(safeStdout, autopilotUsage)
		return 0
	}
	if len(args) > 1 && help(args[1]) {
		if usage, ok := autopilotSubUsage[args[0]]; ok {
			fmt.Fprint(safeStdout, usage)
			return 0
		}
	}
	home := os.Getenv("HOME")
	if home == "" || !filepath.IsAbs(home) {
		return autopilotHandover(args, hAutopilotHome)
	}
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	known := slices.Contains(autopilotSubs, sub)
	var parseErr error
	var plan func(o *runOut) int
	if known {
		if sub == "approve" && slices.ContainsFunc(args[1:], func(a string) bool { return a == "--yes" || strings.HasPrefix(a, "--yes=") }) {
			plan = func(o *runOut) int { o.err(autopilotApproveNoYes + "\n"); return 2 }
		} else if apdgSub(sub) {
			autopilotRestored, autopilotLate = nil, 0
			plan = func(o *runOut) int { return apdgRun(o, home, sub, args[1:]) }
		} else if apfSub(sub) {
			autopilotRestored, autopilotLate = nil, 0
			plan = func(o *runOut) int { return apfRun(o, home, args[1:]) }
		} else if stepSub(sub) {
			autopilotRestored, autopilotLate = nil, 0
			plan = func(o *runOut) int { return stepRun(o, home, args[1:]) }
		} else {
			var flags autopilotFlags
			flags, parseErr = autopilotParse(sub, args[1:])
			if parseErr == nil {
				var reason handoverReason
				autopilotRestored, autopilotLate = nil, 0
				plan, reason = autopilotPlan(home, sub, flags)
				if plan == nil {
					autopilotRestoredFirst(home, true)
					return autopilotHandover(args, reason)
				}
			}
		}
	}
	crumb, logSub := "autopilot", ""
	if sub == "start" || sub == "status" || sub == "stop" || sub == "extend" {
		crumb, logSub = "autopilot "+sub, sub
	}
	before := gatesBreadcrumbName(crumb)
	autopilotSecrets = nil // a fresh process: nothing registered yet
	o := &runOut{redact: autopilotRedact}
	code := 0
	switch {
	case !known:
		o.err(autopilotUsage)
		code = 2
	case parseErr != nil:
		code = autopilotReport(o, sub, parseErr)
	default:
		if text := autopilotRestoredFirst(home, false); text != "" {
			o.err(text)
		}
		code = plan(o)
		if reason := autopilotLate; reason != 0 {
			return autopilotHandover(args, reason) // nothing was written after the restore
		}
	}
	if code != 0 {
		var message any
		if o.last != "" {
			message = jsTrim(o.last)
		}
		nativeVerbFailure("autopilot", logSub, args, code, message, before)
	}
	return code
}

// autopilotReport prints a caught error as `autopilot <sub>: <message>`.
func autopilotReport(o *runOut, sub string, err error) int {
	var fail *runFail
	var stateErr *state.Error
	switch {
	case errors.As(err, &fail):
		o.err(fmt.Sprintf("autopilot %s: %s\n", sub, fail.msg))
		if fail.usage {
			return 2
		}
		return 1
	case errors.As(err, &stateErr):
		o.err(fmt.Sprintf("autopilot %s: %s\n", sub, stateErr.Message))
		return 1
	default:
		o.err(fmt.Sprintf("autopilot %s: %s\n", sub, blockIOMessage(err)))
		return 1
	}
}

var autopilotSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// autopilotPlan reads the record once, before any write, and either returns
// the Go step or the reason Node must run the command.
func autopilotPlan(home, sub string, flags autopilotFlags) (func(o *runOut) int, handoverReason) {
	if raw, has := flags.values["file"]; has && sub == "waive" {
		if _, _, known := roundRepoPath(raw); !known {
			return nil, hAutopilotAction // a path Go does not normalise the way path.posix does
		}
	}
	runID := flags.values["run"]
	now := autopilotNow().Truncate(time.Millisecond) // a JavaScript Date holds ms
	record, err := state.ReadRun(home, runID)
	if err != nil {
		var stateErr *state.Error
		if !errors.As(err, &stateErr) {
			return nil, hAutopilotRecord
		}
		if sub == "level" && !levelPlanKnown(flags) {
			return nil, hAutopilotAction
		}
		// checkApprovals answers nothing for no-run and bad-run-id; the
		// subcommand's own read then refuses (start validates its input first).
		return func(o *runOut) int {
			if (sub == "binnacle" || sub == "log") && flags.bools["json"] && flags.bools["markdown"] {
				return autopilotReport(o, sub, autopilotUsageFail("give --json or --markdown, not both"))
			}
			if sub == "round" {
				if _, invalid := roundUsage(flags); invalid != nil {
					return autopilotReport(o, sub, invalid)
				}
			}
			if sub == "waive" {
				if _, invalid := awUsage(flags); invalid != nil {
					var refused *roundRefused
					if errors.As(invalid, &refused) {
						o.err("autopilot waive: refused — " + refused.message + "\n")
						return 1
					}
					return autopilotReport(o, sub, invalid)
				}
			}
			if sub == "level" {
				if _, _, _, _, invalid := levelUsage(flags); invalid != nil {
					return autopilotReport(o, sub, invalid)
				}
			}
			if sub == "start" {
				if _, invalid := autopilotValidate(flags, now); invalid != nil {
					return autopilotReport(o, sub, invalid)
				}
			}
			if sub == "extend" {
				if _, _, invalid := autopilotExtendInput(flags, now); invalid != nil {
					return autopilotReport(o, sub, invalid)
				}
			}
			if sub == "ask" {
				if _, invalid := autopilotAskInput(flags); invalid != nil {
					return autopilotReport(o, sub, invalid)
				}
			}
			if sub == "approve" {
				if _, invalid := autopilotApproveInput(flags, now); invalid != nil {
					return autopilotReport(o, sub, invalid)
				}
			}
			return autopilotReport(o, sub, err)
		}, 0
	}
	if project, ok := record.Get("project").(string); !ok || !autopilotSlug.MatchString(project) {
		return nil, hAutopilotRecord
	}
	if _, ok := record.Get("workspace").(string); !ok {
		return nil, hAutopilotRecord
	}
	// checkApprovals: an approval whose window is over is restored first
	// (autopilot_restore.go); one that is not due yet changes nothing.
	switch err := autopilot.Approvals(record, now); {
	case errors.Is(err, autopilot.ErrApprovalDue):
		check, restoreErr, reason := autopilotRestore(home, runID, record, now)
		if reason != 0 {
			return nil, reason
		}
		autopilotRestored = check
		if restoreErr != nil {
			// Node's check throws: no lines, the error only
			autopilotRestored = &autopilotCheck{runID: runID, keyRead: check.keyRead}
			return func(o *runOut) int { return autopilotReport(o, sub, restoreErr) }, 0
		}
		// the subcommand reads the record the check left
		if record, err = state.ReadRun(home, runID); err != nil {
			return nil, hAutopilotRecord
		}
	case err != nil:
		return nil, hAutopilotShape
	}
	if sub == "approve" {
		return autopilotApprovePlan(home, runID, record, flags, now)
	}
	read, err := autopilot.ReadGrant(record, now)
	if err != nil {
		return nil, hAutopilotShape // a grant shape Go does not read
	}
	if sub == "ask" {
		return autopilotAskPlan(home, runID, record, flags, read, now)
	}
	if sub == "round" {
		project, _ := record.Get("project").(string)
		rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), project)
		if err != nil {
			return nil, hAutopilotLedger
		}
		if !roundSupported(home, runID, record, flags, rows) {
			return nil, hAutopilotAction
		}
		return func(o *runOut) int { return autopilotRound(o, home, runID, flags) }, 0
	}
	if sub == "waive" {
		project, _ := record.Get("project").(string)
		rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), project)
		if err != nil {
			return nil, hAutopilotLedger
		}
		if !awSupported(home, runID, record, flags, rows) {
			return nil, hAutopilotAction
		}
		return func(o *runOut) int { return autopilotWaive(o, home, runID, flags) }, 0
	}
	if sub == "level" {
		project, _ := record.Get("project").(string)
		rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), project)
		if err != nil {
			return nil, hAutopilotLedger
		}
		if !levelSupported(home, runID, record, flags, rows) {
			return nil, hAutopilotAction
		}
		return func(o *runOut) int { return autopilotLevel(o, home, runID, flags) }, 0
	}
	files := read.Grant != nil && !runTruthy(read.Grant.Get("link")) && (sub == "status" || sub == "stop" && read.State == "active")
	if files || sub == "binnacle" || sub == "log" || sub == "status" && read.Grant != nil {
		rows, ok := autopilotRows(home, record, runID)
		if !ok {
			return nil, hAutopilotLedger
		}
		// the Markdown files and the binnacle read every row: one Go reads
		// differently from Node keeps the command on Node
		if (files || sub == "binnacle" || sub == "log") && !bnSupported(home, runID, rows, record, now) {
			if files {
				return nil, hAutopilotFiles
			}
			return nil, hAutopilotBinnacle
		}
	}
	if text, has := flags.values["link"]; has && sub == "binnacle" {
		if _, _, known := bnParseLink(text); !known {
			return nil, hAutopilotBinnacle // a URL whose WHATWG form Go does not know
		}
	}
	switch sub {
	case "status":
		return func(o *runOut) int { return autopilotStatus(o, home, runID, flags, now) }, 0
	case "stop":
		return func(o *runOut) int { return autopilotStop(o, home, runID, now) }, 0
	case "binnacle", "log":
		return func(o *runOut) int { return autopilotBinnacle(o, home, runID, sub, flags) }, 0
	case "extend":
		return func(o *runOut) int { return autopilotExtend(o, home, runID, flags, now) }, 0
	}
	return func(o *runOut) int { return autopilotStart(o, home, runID, flags, now) }, 0
}

// autopilotRows reads the project's ledger. ok is false when Node could
// read it differently: an unreadable ledger, or a spend row whose ts Go
// cannot date the way Date.parse does.
func autopilotRows(home string, record ledger.Object, runID string) ([]ledger.Row, bool) {
	project, _ := record.Get("project").(string)
	rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), project)
	if err != nil {
		return nil, false
	}
	for _, value := range rows {
		row, ok := value.(map[string]any)
		if !ok || !autopilotSpendRow(row) || row["run"] != runID {
			continue
		}
		if ts, isText := row["ts"].(string); isText {
			if _, ok := autopilotParseTS(ts); !ok {
				return nil, false
			}
		}
	}
	return rows, true
}

func autopilotSpendRow(row map[string]any) bool {
	event := row["event"]
	return (event == "session" || event == "session.background") && row["source"] != "shadow"
}

// autopilotParseTS dates the ISO forms rows carry (Date.parse agrees on them).
func autopilotParseTS(ts string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil || !strings.Contains(ts, "T") {
		return time.Time{}, false
	}
	return t, true
}

var autopilotRoleCategory = map[string]string{"coder": "coding", "reviewer": "review", "judge": "review", "s2": "review", "delegate": "review", "author": "review", "facts": "review"}

// autopilotCategorySpend is categorySpend (src/autopilot/limits.mjs).
func autopilotCategorySpend(rows []ledger.Row, runID, category string, since time.Time) float64 {
	sum := 0.0
	for _, value := range rows {
		row, ok := value.(map[string]any)
		if !ok || !autopilotSpendRow(row) || row["run"] != runID {
			continue
		}
		role, _ := row["role"].(string)
		if c, ok := autopilotRoleCategory[role]; !ok || c != category {
			continue
		}
		if ts, isText := row["ts"].(string); isText {
			if t, ok := autopilotParseTS(ts); ok && t.Before(since) {
				continue
			}
		}
		if cost, known := runstatus.RowUSD(row); known {
			sum += cost
		}
	}
	return runstatus.RoundUSD(sum)
}

var autopilotFixedDeny = ledger.Object{
	{Key: "waive:critical", Value: "waive a critical finding"},
	{Key: "reviews:skip", Value: "close a block without its reviews (--no-require-reviews)"},
	{Key: "limits:change", Value: "change a limit or rule key (budget.*, review.budgets, review.block_budget_tokens, review.block_budget_usd, review.max_rounds_per_file, review.single_reviewer_max_risk, review.multimodel, review.closed_book, review.allow_open_book_codex, thresholds.*, escalation.*, proof.*, system1.*, production.*, autopilot.*)"},
	{Key: "plan:approve", Value: "approve a plan"},
	{Key: "design:approve", Value: "approve a design"},
	{Key: "mvp:approve", Value: "approve an MVP scope and start its clock"},
	{Key: "pr:merge", Value: "merge a pull request"},
	{Key: "destructive", Value: "run a destructive action"},
	{Key: "budget:raise", Value: "raise a budget"},
}

var autopilotAllowable = []string{"waive:warning", "waive:nit", "round:extra", "model:choose", "close:routine", "review:substitute", "human-pass:deferred", autopilot.EvidenceHumanScope, autopilot.AcceptIdenticalScope,
	autopilot.AmendAcceptanceScope, autopilot.AcceptHitScope, autopilot.ProofWaiveScope, autopilot.AcceptLandedScope}

func autopilotFixedDenyScopes() []any {
	out := []any{}
	for _, f := range autopilotFixedDeny {
		out = append(out, f.Key)
	}
	return out
}

func autopilotText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return "null"
	}
	b, _ := ledger.Stringify(v, false)
	return string(b)
}

// autopilotField is `${grant.field}`: undefined when the key is absent.
func autopilotField(o ledger.Object, key string) string {
	if !runHas(o, key) {
		return "undefined"
	}
	return autopilotText(o.Get(key))
}

func autopilotLeft(ms int64) string {
	minutes := ms / 60000
	if ms < 0 {
		minutes = 0
	}
	return fmt.Sprintf("%dh %dm", minutes/60, minutes%60)
}

func autopilotCaps(caps ledger.Object) string {
	keys := []string{}
	for _, f := range caps {
		keys = append(keys, f.Key)
	}
	sortUTF16Strings(keys)
	if len(keys) == 0 {
		return "no caps"
	}
	parts := []string{}
	for _, k := range keys {
		n, _ := caps.Get(k).(float64)
		parts = append(parts, k+" "+statusFixed(n)+" USD")
	}
	return strings.Join(parts, ", ")
}

func sortUTF16Strings(list []string) {
	slices.SortFunc(list, func(a, b string) int {
		return slices.Compare(utf16Units(a), utf16Units(b))
	})
}

func utf16Units(s string) []uint16 {
	out := []uint16{}
	for _, r := range s {
		if r >= 0x10000 {
			r -= 0x10000
			out = append(out, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
		} else {
			out = append(out, uint16(r))
		}
	}
	return out
}

// autopilotPercent is Math.round(stop_at * 100).
func autopilotPercent(v any) string {
	n, _ := v.(float64)
	x := n * 100
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}

func autopilotStrings(v any) []string {
	out := []string{}
	list, _ := v.([]any)
	for _, item := range list {
		s, _ := item.(string)
		out = append(out, s)
	}
	return out
}

func autopilotStatus(o *runOut, home, runID string, flags autopilotFlags, now time.Time) int {
	clock, err := mvpClockRefresh(home, runID, now)
	if err != nil {
		return autopilotReport(o, "status", err)
	}
	checked, err := autopilotCheckExpiry(home, runID, now)
	if err != nil {
		return autopilotReport(o, "status", err)
	}
	grant := checked.Grant
	data := mvpClockStatus(ledger.Object{{Key: "run", Value: runID}}, clock)
	if grant == nil {
		data = append(data, ledger.Object{
			{Key: "state", Value: "none"}, {Key: "grant_id", Value: nil}, {Key: "delegate", Value: nil}, {Key: "until", Value: nil},
			{Key: "time_left_s", Value: nil}, {Key: "scopes", Value: []any{}}, {Key: "deny", Value: []any{}},
			{Key: "fixed_deny", Value: autopilotFixedDenyScopes()}, {Key: "caps", Value: ledger.Object{}}, {Key: "stop_at", Value: nil},
			{Key: "spend", Value: ledger.Object{}}, {Key: "paused", Value: []any{}}, {Key: "link", Value: nil}, {Key: "files", Value: nil},
			{Key: "started_at", Value: nil}, {Key: "stopped_at", Value: nil}, {Key: "expired_at", Value: nil},
		}...)
		if flags.bools["json"] {
			out, _ := ledger.Stringify(data, false) // B874: one compact line
			o.out(string(out) + "\n")
		} else {
			o.out("autopilot run " + runID + ": no grant\n")
		}
		return 0
	}
	record, err := state.ReadRun(home, runID)
	if err != nil {
		return autopilotReport(o, "status", err)
	}
	project, _ := record.Get("project").(string)
	rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), project)
	if err != nil {
		return autopilotReport(o, "status", err)
	}
	since, _ := time.Parse("2006-01-02T15:04:05.000Z", autopilotText(grant.Get("started_at")))
	spend := ledger.Object{
		{Key: "coding", Value: autopilotCategorySpend(rows, runID, "coding", since)},
		{Key: "review", Value: autopilotCategorySpend(rows, runID, "review", since)},
	}
	files := autopilotRecordFiles(o, home, runID, grant, now)
	stateName := checked.State
	if stateName != "run-ended" {
		stateName, _ = autopilot.GrantState(grant, now)
	}
	left := autopilotTimeLeft(grant, stateName, now)
	paused := []string{}
	if p, ok := grant.Get("paused").(ledger.Object); ok {
		for _, f := range p {
			paused = append(paused, f.Key)
		}
	}
	sortUTF16Strings(paused)
	pausedAny := []any{}
	for _, p := range paused {
		pausedAny = append(pausedAny, p)
	}
	data = append(data, ledger.Object{
		{Key: "state", Value: stateName}, {Key: "grant_id", Value: grant.Get("grant_id")}, {Key: "delegate", Value: grant.Get("delegate")},
		{Key: "until", Value: grant.Get("until")}, {Key: "time_left_s", Value: left}, {Key: "scopes", Value: grant.Get("scopes")},
		{Key: "deny", Value: grant.Get("deny")}, {Key: "fixed_deny", Value: autopilotFixedDenyScopes()}, {Key: "caps", Value: grant.Get("caps")},
		{Key: "stop_at", Value: grant.Get("stop_at")}, {Key: "spend", Value: spend}, {Key: "paused", Value: pausedAny},
		{Key: "link", Value: grant.Get("link")}, {Key: "files", Value: autopilotFilesValue(files)}, {Key: "started_at", Value: grant.Get("started_at")},
	}...)
	// JSON.stringify leaves out a key whose value is undefined.
	for _, key := range []string{"stopped_at", "expired_at"} {
		if runHas(grant, key) {
			data = append(data, ledger.Field{Key: key, Value: grant.Get(key)})
		}
	}
	// B626: the owner line of a block whose blockers are all owner-only.
	owner := settleOwnerLines(rows, runID, settleOpenBlock(record))
	if len(owner) > 0 {
		actions := []any{}
		for _, line := range owner {
			actions = append(actions, line)
		}
		data = append(data, ledger.Field{Key: "owner_actions", Value: actions})
	}
	untilDone := autopilot.UntilDone(grant)
	var plannedText string
	if untilDone {
		// B634: the end condition; a clock grant's JSON stays as it was
		var ids []any
		var done int
		plannedText, ids, done = autopilotPlannedText(record, grant)
		data = append(data, ledger.Object{
			{Key: "until_done", Value: true}, {Key: "planned_blocks", Value: ids},
			{Key: "planned_done", Value: float64(done)}, {Key: "done_at", Value: grant.Get("done_at")},
		}...)
	}
	if flags.bools["json"] {
		out, _ := ledger.Stringify(data, false) // B874: one compact line
		o.out(string(out) + "\n")
		return 0
	}
	untilText := autopilotGrantEnd(grant)
	var head string
	switch {
	case stateName == "active" && untilDone && left == nil:
		head = "active · until done (" + autopilotDoneText + "), no deadline"
	case stateName == "active" && untilDone:
		head = "active · until done (" + autopilotDoneText + ") or " + autopilotLeft(int64(left.(float64))*1000) + " left (deadline " + autopilotText(grant.Get("until")) + ")"
	case stateName == "active":
		head = "active · " + autopilotLeft(int64(left.(float64))*1000) + " left (until " + untilText + ")"
	case stateName == "stopped":
		head = "stopped at " + autopilotField(grant, "stopped_at") + " (was until " + untilText + ")"
	case stateName == "run-ended":
		head = "the run has ended; the grant no longer acts (was until " + untilText + ")"
	case grant.Get("done_at") != nil:
		head = "done at " + autopilotText(grant.Get("done_at")) + " · " + autopilotDoneText
	case untilDone:
		head = "expired at " + autopilotText(grant.Get("until")) + " (the deadline, before every planned block closed)"
	default:
		head = "expired at " + untilText
	}
	if untilDone {
		head += "\n  planned   " + plannedText
	}
	caps, _ := grant.Get("caps").(ledger.Object)
	spendParts := []string{}
	for _, c := range []string{"coding", "review"} {
		spent := statusFixed(spend.Get(c).(float64))
		if capValue, ok := caps.Get(c).(float64); ok {
			spendParts = append(spendParts, c+" "+spent+" of "+statusFixed(capValue)+" USD")
		} else {
			spendParts = append(spendParts, c+" "+spent+" USD (no cap)")
		}
	}
	pausedText := "none"
	if len(paused) > 0 {
		pausedText = strings.Join(paused, ", ")
	}
	deny := append(autopilotStrings(grant.Get("deny")), autopilotStrings(autopilotFixedDenyScopes())...)
	if clock.AtRisk {
		o.out("Scope at risk: owner proposal to drop " + strings.Join(clock.ProposedDrop, ", ") + "; approved scope unchanged\n")
	}
	o.out("autopilot run " + runID + ": " + head + "\n" +
		"  grant     " + autopilotText(grant.Get("grant_id")) + "\n" +
		"  delegate  " + autopilotText(grant.Get("delegate")) + "\n" +
		"  allow     " + strings.Join(autopilotStrings(grant.Get("scopes")), ", ") + "\n" +
		"  deny      " + strings.Join(deny, ", ") + "\n" +
		"  budget    " + autopilotCaps(caps) + " · stop at " + autopilotPercent(grant.Get("stop_at")) + "%\n" +
		"  spend     " + strings.Join(spendParts, ", ") + " · paused " + pausedText + "\n" +
		autopilotRecordText(grant.Get("link"), files))
	for _, line := range owner {
		o.out("  " + line + "\n")
	}
	return 0
}

func autopilotStop(o *runOut, home, runID string, now time.Time) int {
	// the expiry check first: an expired grant gets its one expire row and no stop row
	checked, err := autopilotCheckExpiry(home, runID, now)
	if err != nil {
		return autopilotReport(o, "stop", err)
	}
	if checked.State == "expired" {
		return autopilotReport(o, "stop", &runFail{autopilotExpiredMsg(runID, checked.Grant), false})
	}
	var stopped ledger.Object
	workspace := ""
	err = state.UpdateRun(home, runID, func(record *ledger.Object) error {
		workspace, _ = record.Get("workspace").(string)
		grant, _ := record.Get("autopilot").(ledger.Object)
		if grant == nil {
			return &runFail{"run " + runID + " has no autopilot grant", false}
		}
		if record.Get("status") != "active" {
			return &runFail{"run " + runID + " has ended", false}
		}
		stateName, err := autopilot.GrantState(grant, now)
		if err != nil {
			return err
		}
		if stateName == "stopped" {
			return &runFail{"run " + runID + "'s autopilot grant was already stopped at " + autopilotField(grant, "stopped_at"), false}
		}
		if stateName == "expired" {
			return &runFail{autopilotExpiredMsg(runID, grant), false}
		}
		if _, err := autopilotWriteSigned(home, runID, ledger.Object{{Key: "event", Value: "autopilot.stop"}, {Key: "grant_id", Value: grant.Get("grant_id")}, {Key: "ts", Value: autopilotStamp(now)}}); err != nil {
			return err
		}
		grant.Set("status", "stopped")
		grant.Set("stopped_at", autopilotStamp(now))
		record.Set("autopilot", grant)
		stopped = grant
		return nil
	})
	if err != nil {
		return autopilotReport(o, "stop", err)
	}
	o.out("autopilot run " + runID + ": grant " + autopilotText(stopped.Get("grant_id")) + " stopped\n" + autopilotRecordText(stopped.Get("link"), autopilotRecordFiles(o, home, runID, stopped, now)))
	// B799: the run ends with the release check as its final report (exit code unchanged).
	if report := autopilotStopReleaseCheck(workspace); report != "" {
		o.out("\nfinal report (code-forge release check):\n" + report)
	}
	return 0
}

type autopilotGrantInput struct {
	until, delegate string
	scopes, deny    []any
	caps            ledger.Object
	stopAt          float64
	// B634: untilDone grants end when every planned block is closed; until
	// is then the --deadline ("" for none) and planned the --blocks ids.
	untilDone bool
	planned   []any
}

// untilValue is the grant's until: the time, or null for an until-done grant
// with no deadline.
func (in autopilotGrantInput) untilValue() any {
	if in.until == "" {
		return nil
	}
	return in.until
}

// endFields are the until-done keys of the grant and its row (none for a
// grant with --until, which keeps Node's shape).
func (in autopilotGrantInput) endFields() ledger.Object {
	if !in.untilDone {
		return nil
	}
	out := ledger.Object{{Key: "until_done", Value: true}}
	if in.planned != nil {
		out = append(out, ledger.Field{Key: "planned_blocks", Value: in.planned})
	}
	return out
}

var (
	autopilotUntilPattern = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2})(?:\.(\d{1,3}))?)?(Z|([+-])(\d{2}):(\d{2}))$`)
	autopilotMoney        = regexp.MustCompile(`^(?:\d+(?:\.\d+)?|\.\d+)$`)
)

const autopilotUntilExample = "2026-10-07T07:00:00+02:00"

// autopilotUntilMs is untilMs: the calendar-checked epoch ms, or false.
func autopilotUntilMs(text string) (int64, bool) {
	m := autopilotUntilPattern.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	num := func(i int) int { n, _ := strconv.Atoi(m[i]); return n }
	y, mo, d, h, mi, sec := num(1), num(2), num(3), num(4), num(5), num(6)
	frac := 0
	if m[7] != "" {
		frac, _ = strconv.Atoi((m[7] + "00")[:3])
	}
	local := time.Date(y, time.Month(mo), d, h, mi, sec, frac*int(time.Millisecond), time.UTC)
	if local.Year() != y || int(local.Month()) != mo || local.Day() != d || local.Hour() != h || local.Minute() != mi || local.Second() != sec {
		return 0, false
	}
	ms := local.UnixMilli()
	if m[8] == "Z" {
		return ms, true
	}
	oh, om := num(10), num(11)
	if oh > 23 || om > 59 {
		return 0, false
	}
	sign := int64(1)
	if m[9] == "-" {
		sign = -1
	}
	return ms - sign*int64(oh*60+om)*60000, true
}

// autopilotJSSpace is the WhiteSpace and LineTerminator set of String.prototype.trim.
func autopilotJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func autopilotItems(text string) []string {
	out := []string{}
	for _, item := range strings.Split(text, ",") {
		if item = strings.TrimFunc(item, autopilotJSSpace); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func autopilotQuote(s string) string { b, _ := ledger.Stringify(s, false); return string(b) }

func autopilotUsageFail(msg string) error { return &runFail{msg, true} }

// autopilotValidate is validateGrantInput (src/autopilot/grant.mjs).
func autopilotValidate(flags autopilotFlags, now time.Time) (autopilotGrantInput, error) {
	var in autopilotGrantInput
	untilText, ok := flags.values["until"]
	in.untilDone = flags.bools["until-done"]
	_, deadline := flags.values["deadline"]
	_, blocks := flags.values["blocks"]
	switch {
	case ok && in.untilDone:
		return in, autopilotUsageFail("give --until or --until-done, not both")
	case !in.untilDone && deadline:
		return in, autopilotUsageFail("--deadline goes with --until-done; a grant with --until already ends at that time")
	case !in.untilDone && blocks:
		return in, autopilotUsageFail("--blocks goes with --until-done")
	case in.untilDone:
		if deadline {
			until, err := autopilotEndTime("--deadline", flags.values["deadline"], now)
			if err != nil {
				return in, err
			}
			in.until = until
		}
		if blocks {
			in.planned = []any{}
			for _, id := range autopilotItems(flags.values["blocks"]) {
				if !slices.Contains(in.planned, any(id)) {
					in.planned = append(in.planned, id)
				}
			}
			if len(in.planned) == 0 {
				return in, autopilotUsageFail("--blocks needs one or more block ids, e.g. B1,B2")
			}
		}
	case !ok:
		return in, autopilotUsageFail("--until is required: an ISO-8601 time with an offset, e.g. " + autopilotUntilExample)
	default:
		until, err := autopilotEndTime("--until", untilText, now)
		if err != nil {
			return in, err
		}
		in.until = until
	}
	delegate := flags.values["delegate"]
	if delegate != "L2" && delegate != "L3" {
		return in, autopilotUsageFail("--delegate must be L2 or L3")
	}
	in.delegate = delegate
	allowable := strings.Join(autopilotAllowable, ", ")
	in.scopes = []any{}
	for _, scope := range autopilotItems(flags.values["allow"]) {
		if slices.Contains(in.scopes, any(scope)) {
			continue
		}
		in.scopes = append(in.scopes, scope)
	}
	if len(in.scopes) == 0 {
		return in, autopilotUsageFail("--allow is required: one or more of " + allowable)
	}
	for _, s := range in.scopes {
		scope := s.(string)
		if why, fixed := autopilotFixedDeny.Get(scope).(string); fixed && runHas(autopilotFixedDeny, scope) {
			return in, autopilotUsageFail("scope " + scope + " is on the fixed deny list and can never be allowed (" + why + ")")
		}
		if !slices.Contains(autopilotAllowable, scope) {
			return in, autopilotUsageFail("unknown scope " + autopilotQuote(scope) + " in --allow; allowable scopes: " + allowable)
		}
	}
	in.deny = []any{}
	if text, given := flags.values["deny"]; given {
		named := []string{}
		for _, scope := range autopilotItems(text) {
			if !slices.Contains(named, scope) {
				named = append(named, scope)
			}
		}
		if len(named) == 0 {
			return in, autopilotUsageFail("--deny needs one or more scopes")
		}
		for _, scope := range named {
			if !slices.Contains(autopilotAllowable, scope) && !runHas(autopilotFixedDeny, scope) {
				return in, autopilotUsageFail("unknown scope " + autopilotQuote(scope) + " in --deny; allowable scopes: " + allowable)
			}
		}
		for _, scope := range named {
			if slices.Contains(autopilotAllowable, scope) {
				in.deny = append(in.deny, scope)
			}
		}
	}
	for _, s := range in.scopes {
		if slices.Contains(in.deny, s) {
			return in, autopilotUsageFail("scope " + s.(string) + " is in both --allow and --deny; name it in one of them")
		}
	}
	in.caps = ledger.Object{}
	if text, given := flags.values["budget"]; given {
		items := autopilotItems(text)
		if len(items) == 0 {
			return in, autopilotUsageFail("--budget needs <category>=<usd>, e.g. review=5,coding=20")
		}
		for _, item := range items {
			category, raw, _ := strings.Cut(item, "=")
			if category != "coding" && category != "review" {
				return in, autopilotUsageFail("unknown budget category " + autopilotQuote(category) + "; categories: coding, review")
			}
			if runHas(in.caps, category) {
				return in, autopilotUsageFail("budget category " + category + " given more than once")
			}
			usd, ok := autopilotAmount(raw)
			if !ok || !(usd > 0) {
				return in, autopilotUsageFail("budget for " + category + " must be a number of USD above 0, e.g. " + category + "=5")
			}
			in.caps = append(in.caps, ledger.Field{Key: category, Value: usd})
		}
	}
	in.stopAt = 0.9
	if text, given := flags.values["stop-at"]; given {
		value, ok := autopilotAmount(text)
		if !ok || !(value > 0 && value <= 1) {
			return in, autopilotUsageFail("--stop-at must be a number above 0 and at most 1, e.g. 0.9")
		}
		in.stopAt = value
	}
	return in, nil
}

// autopilotEndTime is parseUntil for a grant end flag (--until, --deadline):
// an ISO-8601 time with an offset, after now, at most 24 h ahead.
func autopilotEndTime(flag, text string, now time.Time) (string, error) {
	ms, ok := autopilotUntilMs(text)
	if !ok {
		return "", autopilotUsageFail(flag + " must be an ISO-8601 time with an offset (Z or ±hh:mm), e.g. " + autopilotUntilExample)
	}
	if ms <= now.UnixMilli() {
		return "", autopilotUsageFail(flag + " is in the past; give a time after now, at most 24 h ahead")
	}
	if ms-now.UnixMilli() > 24*60*60*1000 {
		return "", autopilotUsageFail(flag + " is more than 24 h ahead; a grant lasts at most 24 h")
	}
	return autopilotStamp(time.UnixMilli(ms)), nil
}

// autopilotAmount is MONEY_PATTERN then a finite Number(raw).
func autopilotAmount(raw string) (float64, bool) {
	if !autopilotMoney.MatchString(raw) {
		return 0, false
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
		return 0, false
	}
	return n, true
}

func autopilotStart(o *runOut, home, runID string, flags autopilotFlags, now time.Time) int {
	record, err := state.ReadRun(home, runID)
	if err != nil {
		return autopilotReport(o, "start", err)
	}
	if err = mvpStartCheck(home, runID, record, flags); err != nil {
		return autopilotReport(o, "start", err)
	}
	if err = mvpDeliveryTarget(home, runID, record, flags, now); err != nil {
		return autopilotReport(o, "start", err)
	}
	in, err := autopilotValidate(flags, now) // refuse bad input before asking anyone
	if err != nil {
		return autopilotReport(o, "start", err)
	}
	record, err = state.ReadRun(home, runID)
	if err != nil {
		return autopilotReport(o, "start", err)
	}
	if record.Get("status") != "active" {
		return autopilotReport(o, "start", &runFail{"run " + runID + " has ended", false})
	}
	if slices.Contains(in.scopes, any(autopilot.EvidenceHumanScope)) && !autoPassEnabled(record) {
		return autopilotReport(o, "start", &runFail{autoPassOff, false})
	}
	if slices.Contains(in.scopes, any(autopilot.AcceptIdenticalScope)) {
		if _, err := rebaseIdenticalSources(record); err != nil {
			return autopilotReport(o, "start", err)
		}
	}
	before, err := autopilotCheckExpiry(home, runID, now)
	if err != nil {
		return autopilotReport(o, "start", err)
	}
	if before.State == "active" {
		return autopilotReport(o, "start", &runFail{autopilot.ActiveGrantMessage(runID, autopilotGrantEnd(before.Grant)), false})
	}
	startedAt := now
	if !flags.bools["yes"] {
		if !autopilotIsTTY() {
			o.err("autopilot start: no terminal to confirm; the owner starts autopilot — pass --yes to start it without a prompt\n")
			return 2
		}
		confirm := autopilotConfirm
		if !autopilotPromptable() {
			confirm = autopilotConfirmPiped // stdout is a file or a pipe: clack writes its frames there
		}
		answer, err := confirm("Start autopilot for run " + runID + " " + autopilotEndText(in.untilValue(), in.untilDone) + "?")
		if err != nil {
			o.err("autopilot start: " + err.Error() + "\n") // Node's catch: a failed prompt is exit 1
			return 1
		}
		if answer != humanask.Confirmed {
			o.out("cancelled — no grant\n")
			return 1
		}
		// the prompt may have waited: --until is checked again (future, at most 24 h) against now
		startedAt = autopilotNow().Truncate(time.Millisecond)
		if in, err = autopilotValidate(flags, startedAt); err != nil {
			return autopilotReport(o, "start", err)
		}
		now = startedAt
	}
	// startGrant: the expiry check again, then under the run lock.
	if _, err := autopilotCheckExpiry(home, runID, now); err != nil {
		return autopilotReport(o, "start", err)
	}
	id, err := autopilotGrantID()
	if err != nil {
		return autopilotReport(o, "start", err)
	}
	ts := autopilotStamp(now)
	grant := ledger.Object{{Key: "grant_id", Value: id}, {Key: "status", Value: "active"}, {Key: "until", Value: in.untilValue()}}
	grant = append(grant, in.endFields()...)
	grant = append(grant, ledger.Object{
		{Key: "delegate", Value: in.delegate},
		{Key: "scopes", Value: in.scopes}, {Key: "deny", Value: in.deny}, {Key: "caps", Value: in.caps}, {Key: "stop_at", Value: in.stopAt},
		{Key: "started_at", Value: ts}, {Key: "stopped_at", Value: nil}, {Key: "expired_at", Value: nil}, {Key: "link", Value: nil},
	}...)
	err = state.UpdateRun(home, runID, func(record *ledger.Object) error {
		if err := mvpStartCheck(home, runID, *record, flags); err != nil {
			return err
		}
		if record.Get("status") != "active" {
			return &runFail{"run " + runID + " has ended", false}
		}
		if previous, ok := record.Get("autopilot").(ledger.Object); ok {
			if s, err := autopilot.GrantState(previous, now); err == nil && s == "active" {
				return &runFail{autopilot.ActiveGrantMessage(runID, autopilotGrantEnd(previous)), false}
			}
		}
		if slices.Contains(in.scopes, any(autopilot.EvidenceHumanScope)) && !autoPassEnabled(*record) {
			return &runFail{autoPassOff, false}
		}
		if slices.Contains(in.scopes, any(autopilot.AcceptIdenticalScope)) {
			if _, err := rebaseIdenticalSources(*record); err != nil {
				return err
			}
		}
		if err := mvpDeliveryTarget(home, runID, *record, flags, now); err != nil {
			return err
		}
		// the row first: a grant stored without its signed row would act unrecorded
		row := ledger.Object{
			{Key: "event", Value: "autopilot.grant"}, {Key: "grant_id", Value: id}, {Key: "scopes", Value: in.scopes}, {Key: "deny", Value: in.deny},
			{Key: "delegate", Value: in.delegate}, {Key: "until", Value: in.untilValue()},
		}
		row = append(row, in.endFields()...)
		row = append(row, ledger.Object{{Key: "caps", Value: in.caps}, {Key: "stop_at", Value: in.stopAt}, {Key: "ts", Value: ts}}...)
		if target := flags.values["target"]; target != "" {
			row.Set("target", target)
			record.Set("autopilot_target", ledger.Object{{Key: "grant_id", Value: id}, {Key: "target", Value: target}})
		} else {
			record.Delete("autopilot_target")
		}
		if _, err := autopilotWriteSigned(home, runID, row); err != nil {
			return err
		}
		record.Set("autopilot", grant)
		return nil
	})
	if err != nil {
		return autopilotReport(o, "start", err)
	}
	scopes := autopilotStrings(in.scopes)
	window := "no deadline"
	if in.until != "" {
		until, _ := time.Parse("2006-01-02T15:04:05.000Z", in.until)
		window = autopilotLeft(until.UnixMilli() - now.UnixMilli())
	}
	o.out("autopilot run " + runID + ": grant " + id + " active " + autopilotEndText(in.untilValue(), in.untilDone) + " (" + window + ")\n" +
		"  delegate " + in.delegate + " · allow " + strings.Join(scopes, ", ") + " · budget " + autopilotCaps(in.caps) + " · stop at " + autopilotPercent(in.stopAt) + "%\n")
	return 0
}
