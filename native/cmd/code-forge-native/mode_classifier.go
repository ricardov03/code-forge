package main

import (
	"math"
	"os"
	"strings"
	"unicode"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/owned"

	"github.com/ricardov03/code-forge/native/jev"
	"github.com/ricardov03/code-forge/native/ledger"
)

// modeRules is monotonic: every signal can raise the floor to plan, none
// can lower it. File count is deliberately absent from the decision.
// Unknown risk or resumability is a plan decision, never a brief default.
func modeRules(facts ledger.Object) ledger.Object {
	facts = modeTaskFacts(nil, facts)
	result := func(mode, reason string) ledger.Object {
		return ledger.Object{{Key: "mode", Value: mode}, {Key: "reason", Value: reason}}
	}
	if facts.Get("previous_mode") == "plan" || facts.Get("s1_mode") == "plan" {
		return result("plan", "an owner or S1 signal requires a plan")
	}
	if facts.Get("classification_failed") == true {
		return result("plan", "classification failed")
	}
	for _, key := range []string{"touchesMigration", "touchesPolicyOrMiddleware", "pathFloorHit"} {
		if facts.Get(key) == true {
			return result("plan", "risk floor: "+key)
		}
	}
	for _, word := range autopilotStrings(facts.Get("keywordsFound")) {
		switch strings.ToLower(word) {
		case "auth", "webhook", "money", "security", "migration":
			return result("plan", "risk floor: "+word)
		}
	}
	risk, ok := facts.Get("risk").(float64)
	if !ok || math.IsNaN(risk) || math.IsInf(risk, 0) || risk < 0 || risk > 3 {
		return result("plan", "classification failed: missing or invalid risk")
	}
	if risk >= 2 {
		return result("plan", "risk of silent data or money errors")
	}
	for _, key := range []string{"understood", "contained", "resumable_from_diff"} {
		if facts.Get(key) != true {
			return result("plan", "task is not proven "+key)
		}
	}
	return result("brief", "understood, contained, low risk and resumable from git diff")
}

// modeClassify asks S1 for evidence, then applies the deterministic floor.
// No key, a disabled question, uncertain or malformed answers fail to plan.
// It never resolves credentials from the keychain.
func modeClassify(cfg map[string]any, facts ledger.Object, rulesOnly bool) ledger.Object {
	facts = modeTaskFacts(cfg, facts)
	if rulesOnly {
		return modeRules(facts)
	}
	fail := func(reason string) ledger.Object {
		return ledger.Object{{Key: "mode", Value: "plan"}, {Key: "reason", Value: "classification failed: " + reason}}
	}
	task, ok := facts.Get("task").(string)
	if !ok || strings.TrimSpace(task) == "" {
		return fail("no task brief")
	}
	sys, _ := cfg["system1"].(map[string]any)
	for _, id := range autopilotStrings(sys["disable"]) {
		if id == "mode" || id == "risk" {
			return fail("S1 question disabled")
		}
	}
	key := modeEnvKey(cfg)
	if key == "" {
		return fail("no S1 environment key")
	}
	questions := ledger.Object{}
	riskCall := &b550JevCall{id: "risk"}
	// Reuse the shipped risk criteria, including project criteria overrides.
	if !b550JevPayload(riskCall, cfg, sys, config.Ordered{}) {
		return fail("invalid risk criteria")
	}
	questions = append(questions, riskCall.questions...)
	for _, q := range []struct{ id, instruction string }{
		{"understood", "Is the task understood, with a concrete expected result and verifiable acceptance tests?"},
		{"contained", "Is the task contained, following known behavior without unresolved design or dependencies?"},
		{"resumable_from_diff", "Could a fresh coder resume safely using only the brief and git diff, with no hidden decisions, external state or migration sequencing?"},
	} {
		questions.Set(q.id, ledger.Object{{Key: "type", Value: "noul"}, {Key: "instructions", Value: q.instruction}, {Key: "criteria", Value: b550YesNo}})
	}
	opts := b550JevOpts
	opts.Key, opts.State, opts.Questions = key, facts, questions
	res, err := jev.Ask(opts)
	if err != nil || !res.OK {
		return fail("S1 request unavailable")
	}
	body, err := ledger.DecodeValue(res.Raw)
	if err != nil {
		return fail("invalid S1 response")
	}
	obj, _ := body.(ledger.Object)
	answers, _ := obj.Get("answers").(ledger.Object)
	assessed := facts.Clone()
	bands := &b550JevCall{id: "mode"}
	if !b550JevBands(bands, cfg) {
		return fail("invalid S1 thresholds")
	}
	for _, id := range []string{"risk", "understood", "contained", "resumable_from_diff"} {
		answer, _ := answers.Get(id).(ledger.Object)
		expectedType := "noul"
		if id == "risk" {
			expectedType = "score"
		}
		if answer.Get("type") != expectedType {
			return fail("invalid S1 " + id + " type")
		}
		decision, valid := b550JevDecide(answer, bands.bands)
		if !valid || decision.Get("decided") != true {
			return fail("missing or uncertain S1 " + id)
		}
		// S1 may raise risk or reject a positive claim, never erase a floor.
		if id == "risk" {
			value, _ := decision.Get("value").(float64)
			if old, ok := assessed.Get(id).(float64); !ok || value > old {
				assessed.Set(id, value)
			}
		} else if assessed.Get(id) != false {
			assessed.Set(id, decision.Get("value"))
		}
	}
	return modeRules(assessed)
}

func modeEnvKey(cfg map[string]any) string {
	name := "CODE_FORGE_KEY_JEV"
	keys, _ := cfg["keys"].(map[string]any)
	if ref, ok := keys["jev"].(string); ok {
		if !strings.HasPrefix(ref, "env:") {
			return ""
		}
		name = strings.TrimPrefix(ref, "env:")
	}
	return os.Getenv(name)
}

// Facts discovered deterministically from the brief can only add risk floors.
func modeTaskFacts(cfg map[string]any, facts ledger.Object) ledger.Object {
	facts = facts.Clone()
	task, _ := facts.Get("task").(string)
	for _, word := range strings.FieldsFunc(strings.ToLower(task), func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch word {
		case "migration", "migrations":
			facts.Set("touchesMigration", true)
		case "auth", "authentication", "authorization", "security", "money", "payments", "webhook", "webhooks":
			facts.Set("pathFloorHit", true)
		}
	}
	proof, _ := cfg["proof"].(map[string]any)
	tiers, _ := proof["tiers"].(map[string]any)
	high, _ := tiers["high"].(map[string]any)
	paths, _ := high["paths"].([]any)
	for _, path := range autopilotStrings(facts.Get("paths")) {
		if owned.OwnsFile(paths, nil, path) {
			facts.Set("pathFloorHit", true)
		}
	}
	return facts
}
