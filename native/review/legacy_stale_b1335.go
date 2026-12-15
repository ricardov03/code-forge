package review

// ApprovalHasLegacyStale rejects approvals from the old rule that dropped a
// missing quote as gone. Rows and approvals are decoded project-ledger JSON;
// outcome presence, rather than its value, distinguishes the newer rule.
// Cache provenance must be checked against the source run as well.
func ApprovalHasLegacyStale(rows []any, approval map[string]any) bool {
	if approval["source"] == "cache" {
		if from, ok := approval["from"].(map[string]any); ok && ApprovalHasLegacyStale(rows, from) {
			return true
		}
	}
	run, _ := approval["run"].(string)
	file, _ := approval["file"].(string)
	round, ok := numberIn(approval["round"])
	if run == "" || file == "" || !ok {
		return false
	}
	for _, value := range rows {
		row, ok := value.(map[string]any)
		if !ok || row["event"] != "review.stale_finding" || row["run"] != run || row["file"] != file || row["round"] != round {
			continue
		}
		if _, has := row["outcome"]; has {
			continue
		}
		if block, has := row["block"]; has && block != approval["block"] {
			continue
		}
		return true
	}
	return false
}
