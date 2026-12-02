package main

func init() {
	helpCommands = append(helpCommands,
		helpEntry{name: "architect apply", summary: "Prepare architecture foundations", usage: "usage: code-forge architect apply [--dry-run] [--json]\n", options: []helpOption{{"--dry-run", "Preview without writing"}, helpJSONOption}},
		helpEntry{name: "architect rules", summary: "List architecture rule status and promotion candidates", usage: "usage: code-forge architect rules [--json]\n", options: []helpOption{helpJSONOption}},
		helpEntry{name: "architect docs-check", summary: "Verify the selected live documentation MCP answers", usage: "usage: code-forge architect docs-check [--server <id>] [--timeout-ms <n>] [--json]\n", options: []helpOption{{"--server <id>", "Probe one selected server"}, {"--timeout-ms <n>", "Per-server deadline in milliseconds"}, helpJSONOption}},
		helpEntry{name: "gates precommit", summary: "Run only hard architecture checks", usage: "usage: code-forge gates precommit [--json]\n", options: []helpOption{helpJSONOption}},
	)
	helpRefs["architect apply"] = helpRef{when: "After recording decisions: prepare rules, gates, docs MCP registration and a foundations block without running installs.", related: []string{"architect", "architect check", "gates precommit"}, examples: []helpRefExample{helpRefEx("none", "architect apply --dry-run --json")}, flags: map[string]string{"--dry-run": "Preview planned commands and files without writes."}}
	helpRefs["architect rules"] = helpRef{when: "Inspect selected machine and soft rule status; machine-false rows are the promotion list.", related: []string{"architect apply"}, examples: []helpRefExample{helpRefEx("none", "architect rules --json")}}
	helpRefs["architect docs-check"] = helpRef{when: "Prove the registered pack docs MCP answers its live documentation probe; a missing/error/timeout response is a red gate.", related: []string{"architect apply", "gates precommit"}, examples: []helpRefExample{helpRefEx("none", "architect docs-check --json")}, flags: map[string]string{"--server": "One selected server id; absent probes all selected servers.", "--timeout-ms": "Deadline per server, 1..60000 milliseconds; default 10000."}}
	helpRefs["gates precommit"] = helpRef{when: "Before review and commit: run the same hard custom checks enforced at close and land.", related: []string{"gates run", "architect apply"}, examples: []helpRefExample{helpRefEx("none", "gates precommit --json")}}
}
