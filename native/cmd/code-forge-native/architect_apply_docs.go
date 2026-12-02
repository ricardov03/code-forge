package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"time"

	"github.com/ricardov03/code-forge/native/architecture"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/packs"
)

func architectDocsServers(p architecture.Project) []packs.DocsMCP {
	out := []packs.DocsMCP{}
	seen := map[string]bool{}
	for _, e := range p.Selection.Packages {
		if e.DocsMCP != nil && !seen[e.DocsMCP.Name] {
			out = append(out, *e.DocsMCP)
			seen[e.DocsMCP.Name] = true
		}
	}
	return out
}
func architectDocsRegistration(root string, servers []packs.DocsMCP) (string, error) {
	cfg := map[string]any{}
	file := filepath.Join(root, ".mcp.json")
	b, err := os.ReadFile(file)
	if err == nil {
		if err = json.Unmarshal(b, &cfg); err != nil {
			return "", fmt.Errorf("invalid .mcp.json")
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if cfg == nil {
		return "", fmt.Errorf(".mcp.json must be an object")
	}
	all := map[string]any{}
	if value, present := cfg["mcpServers"]; present {
		var ok bool
		all, ok = value.(map[string]any)
		if !ok {
			return "", fmt.Errorf(".mcp.json mcpServers must be an object")
		}
	}
	for _, s := range servers {
		desired := map[string]any{"command": s.Command, "args": s.Args}
		if old, present := all[s.Name]; present && !reflect.DeepEqual(old, desired) {
			// JSON arrays decode to []any; compare JSON representations.
			a, _ := json.Marshal(old)
			b, _ := json.Marshal(desired)
			if string(a) != string(b) {
				return "", fmt.Errorf("docs MCP registration conflicts with %s", s.Name)
			}
		}
		all[s.Name] = desired
	}
	cfg["mcpServers"] = all
	b, err = json.MarshalIndent(cfg, "", "  ")
	return string(b) + "\n", err
}
func architectDocsCheck(args []string) (func(io.Writer, io.Writer) int, handoverReason, bool) {
	return func(out, errOut io.Writer) int {
		flags, pos, problem := nodeFlags(args, []string{"json"}, []string{"server", "timeout-ms"})
		if problem != "" || len(pos) != 1 {
			fmt.Fprintln(errOut, "usage: code-forge architect docs-check [--server <id>] [--timeout-ms <n>] [--json]")
			return 2
		}
		timeout := 10000
		if raw, ok := flags["timeout-ms"]; ok {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 60000 {
				fmt.Fprintln(errOut, "docs-check timeout-ms must be 1..60000")
				return 2
			}
			timeout = n
		}
		root := physicalCwd()
		cfg, err := config.Load(root)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		p, err := architecture.Read(root, cfg)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		servers := architectDocsServers(p)
		if len(servers) == 0 {
			fmt.Fprintln(errOut, "no docs MCP declared by the selected pack")
			return 1
		}
		// Refuse absent or changed registration before probing the trusted declaration.
		expected, err := architectDocsRegistration(root, servers)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		actual, err := os.ReadFile(filepath.Join(root, ".mcp.json"))
		if err != nil {
			fmt.Fprintln(errOut, "docs MCP must be registered; run architect apply")
			return 1
		}
		var a, b any
		if json.Unmarshal(actual, &a) != nil || json.Unmarshal([]byte(expected), &b) != nil || !reflect.DeepEqual(a, b) {
			fmt.Fprintln(errOut, "docs MCP must be registered; run architect apply")
			return 1
		}
		checked := []string{}
		for _, s := range servers {
			if selected := flags["server"]; selected != "" && selected != s.Name {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Millisecond)
			err = packs.ProbeDocs(ctx, root, s)
			cancel()
			if err != nil {
				fmt.Fprintln(errOut, err)
				if _, yes := flags["json"]; yes {
					architectJSON(out, map[string]any{"ok": false, "server": s.Name})
				}
				return 1
			}
			checked = append(checked, s.Name)
		}
		if len(checked) == 0 {
			fmt.Fprintln(errOut, "unknown docs MCP "+flags["server"])
			return 1
		}
		if _, yes := flags["json"]; yes {
			return architectJSON(out, map[string]any{"ok": true, "servers": checked})
		}
		for _, name := range checked {
			fmt.Fprintln(out, "docs MCP "+name+" answered")
		}
		return 0
	}, 0, true
}
