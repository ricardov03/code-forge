package session

import (
	"strings"
	"testing"
)

// B1316: the cost of a claude session is the total_cost_usd the CLI printed.

// b1316Answer is a claude answer as the CLI prints it, most of its input from
// the cache, with cost as the text of its total_cost_usd field ("" = no field).
func b1316Answer(cost string) string {
	if cost != "" {
		cost = `"total_cost_usd":` + cost + `,`
	}
	return `{"type":"result","subtype":"success","is_error":false,"num_turns":1,"result":"fine",` + cost + `"usage":{"input_tokens":4,"cache_creation_input_tokens":21000,"cache_read_input_tokens":84000,"output_tokens":900}}`
}

// Only an amount above zero from the claude CLI is a reported cost: any other
// value and any other provider keep the price table and stay "estimated".
func TestB1316OtherwisePriceTable(t *testing.T) {
	codex := `{"type":"thread.started","thread_id":"t1"}` + "\n" + `{"type":"item.completed","item":{"type":"agent_message","text":"{\"passed\":true,\"summary\":\"fine\",\"reviewed_hunks\":[\"h1\"],\"findings\":[]}"}}` + "\n" + `{"type":"turn.completed","total_cost_usd":0.5,"usage":{"input_tokens":1000,"cached_input_tokens":0,"output_tokens":1000}}` + "\n"
	for name, c := range map[string]struct {
		cli    b1323CLI
		usd    any
		source string
	}{
		"claude amount":        {b1323CLI{"claude", b1316Answer("0.12345678"), "", 0}, 0.12345678, "reported"},
		"claude no usage":      {b1323CLI{"claude", `{"is_error":false,"result":"fine","total_cost_usd":0.25}`, "", 0}, 0.25, "reported"},
		"claude missing":       {b1323CLI{"claude", b1316Answer(""), "", 0}, 0.3177, "estimated"},
		"claude zero":          {b1323CLI{"claude", b1316Answer("0"), "", 0}, 0.3177, "estimated"},
		"claude negative":      {b1323CLI{"claude", b1316Answer("-0.5"), "", 0}, 0.3177, "estimated"},
		"claude text":          {b1323CLI{"claude", b1316Answer(`"0.5"`), "", 0}, 0.3177, "estimated"},
		"claude null":          {b1323CLI{"claude", b1316Answer("null"), "", 0}, 0.3177, "estimated"},
		"claude true":          {b1323CLI{"claude", b1316Answer("true"), "", 0}, 0.3177, "estimated"},
		"claude too large":     {b1323CLI{"claude", b1316Answer("1e999"), "", 0}, nil, "estimated"},
		"claude after a fault": {b1323CLI{"claude", b1323Real, "", 1}, 0.0008, "estimated"},
		"codex":                {b1323CLI{"codex", codex, "", 0}, 0.005, "estimated"},
		"grok":                 {b1323CLI{"grok", `{"text":"fine","total_cost_usd":0.5,"usage":{"prompt_tokens":1000,"completion_tokens":1000}}`, "", 0}, 0.004, "estimated"},
	} {
		t.Run(name, func(t *testing.T) {
			got := b1323Spawn(t, c.cli)
			row := got.rows[len(got.rows)-1]
			usd, isNumber := row.Get("usd").(float64)
			if !isNumber || c.usd != nil && usd != c.usd || row.Get("cost_source") != c.source {
				t.Fatalf("row usd %v, cost_source %v, want %v, %s", row.Get("usd"), row.Get("cost_source"), c.usd, c.source)
			}
			for _, key := range got.res {
				if strings.Contains(key.Key, "usd") {
					t.Fatalf("the result has the field %q outside its row", key.Key)
				}
			}
		})
	}
}
