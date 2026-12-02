package packs

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// ProbeDocs performs a stdio MCP handshake and a live documentation tool call.
// It never uses a shell. The caller owns the deadline; stdout is bounded and
// the child is canceled and reaped even when it ignores stdin EOF.
func ProbeDocs(ctx context.Context, root string, d DocsMCP) error {
	childCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(childCtx, d.Command, d.Args...)
	cmd.Dir = root
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		stdin.Close()
		return fmt.Errorf("docs MCP %s did not answer: could not start", d.Name)
	}
	defer func() { stdin.Close(); cancel(); _ = cmd.Wait() }()
	scanner := bufio.NewScanner(io.LimitReader(stdout, 2<<20))
	scanner.Buffer(make([]byte, 4096), 1<<20)
	encoder := json.NewEncoder(stdin)
	fail := func(why string) error { return fmt.Errorf("docs MCP %s did not answer: %s", d.Name, why) }
	request := func(id int, method string, params any) (json.RawMessage, error) {
		if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
			return nil, fail("request write failed")
		}
		for n := 0; n < 32 && scanner.Scan(); n++ {
			var reply struct {
				JSONRPC string          `json:"jsonrpc"`
				ID      json.RawMessage `json:"id"`
				Result  json.RawMessage `json:"result"`
				Error   json.RawMessage `json:"error"`
			}
			if json.Unmarshal(scanner.Bytes(), &reply) != nil {
				return nil, fail("invalid JSON response")
			}
			if len(reply.ID) == 0 {
				continue
			}
			var got int
			if json.Unmarshal(reply.ID, &got) != nil || got != id {
				continue
			}
			if reply.JSONRPC != "2.0" || len(reply.Error) > 0 && string(reply.Error) != "null" || len(reply.Result) == 0 || string(reply.Result) == "null" {
				return nil, fail("invalid or error response")
			}
			return reply.Result, nil
		}
		if ctx.Err() != nil {
			return nil, fail("deadline or cancellation")
		}
		return nil, fail("no matching response")
	}
	raw, err := request(1, "initialize", map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "code-forge", "version": "1"}})
	if err != nil {
		return err
	}
	var init struct {
		Protocol string `json:"protocolVersion"`
	}
	if json.Unmarshal(raw, &init) != nil || init.Protocol == "" {
		return fail("invalid initialize result")
	}
	if err = encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); err != nil {
		return fail("initialization notification failed")
	}
	raw, err = request(2, "tools/list", map[string]any{})
	if err != nil {
		return err
	}
	var tools struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if json.Unmarshal(raw, &tools) != nil || len(tools.Tools) == 0 {
		return fail("no documentation tools")
	}
	if d.Tool == "" {
		return nil
	}
	found := false
	for _, t := range tools.Tools {
		found = found || t.Name == d.Tool
	}
	if !found {
		return fail("documentation tool " + d.Tool + " is missing")
	}
	args := d.Arguments
	if args == nil {
		args = map[string]any{}
	}
	raw, err = request(3, "tools/call", map[string]any{"name": d.Tool, "arguments": args})
	if err != nil {
		return err
	}
	var result struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &result) != nil || result.IsError {
		return fail("documentation tool failed")
	}
	for _, c := range result.Content {
		if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
			return nil
		}
	}
	return fail("empty documentation response")
}
