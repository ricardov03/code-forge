package review

// B545: the judge packet (packet.mjs assembleJudgePacket) for the dual-lens
// and consensus plans: the judge lens, both reviewers' reports and the hunk
// list (the diff itself only with review.judge_sees_diff). B537: the moved
// text (movedOf) goes before the diff when it is not empty. B1404: a changed
// answer schema goes there too, dropped when the packet is then over judge_in.

import (
	"strings"

	"github.com/ricardov03/code-forge/native/ledger"
)

// contextValue is the packet's context_mode; a judge packet has none (null).
func (p *Packet) contextValue() any {
	if p.ContextMode == "" {
		return nil
	}
	return p.ContextMode
}

// stringifyOne is JSON.stringify(v, null, 1).
func stringifyOne(v any) (string, error) {
	data, err := ledger.Stringify(v, true)
	if err != nil {
		return "", err
	}
	lines := strings.Split(string(data), "\n")
	for i, l := range lines {
		n := len(l) - len(strings.TrimLeft(l, " "))
		lines[i] = l[n/2:]
	}
	return strings.Join(lines, "\n"), nil
}

func assembleJudgePacket(d *FileDiff, reportA, reportB any, cfg map[string]any, moved string) (*Packet, error) {
	lens, err := LoadLens("judge")
	if err != nil {
		return nil, err
	}
	a, err := stringifyOne(reportA)
	if err != nil {
		return nil, err
	}
	b, err := stringifyOne(reportB)
	if err != nil {
		return nil, err
	}
	headers := []string{}
	diff := []string{"file: " + d.File, "hunks:"}
	for _, h := range d.Hunks {
		headers = append(headers, h.Header)
		diff = append(diff, "- "+h.Header)
	}
	if section(cfg, "review")["judge_sees_diff"] == true {
		diff = append(diff, "", trimEnd(d.DiffText))
	}
	parts := []string{"# code-forge review packet", "## lens", lens, "## reviewer A", a, "## reviewer B", b}
	if moved != "" {
		parts = append(parts, moved)
	}
	budget := BudgetFor(cfg, "judge_in")
	build := func(schema string) (string, int) {
		all := append([]string{}, parts...)
		if schema != "" {
			all = append(all, schema)
		}
		text := strings.Join(append(all, "## diff", strings.Join(diff, "\n"), ""), "\n")
		return text, EstimateTokens(text)
	}
	schema := answerSchemaSection(d.AnswerSchema, budget)
	text, tokens := build(schema)
	if schema != "" && tokens > budget {
		text, tokens = build("")
	}
	return &Packet{Status: "ok", Text: text, HunkHeaders: headers, TokensIn: tokens, Budget: budget}, nil
}
