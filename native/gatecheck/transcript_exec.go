package gatecheck

import "strings"

// codexExecLines recognizes the human-readable Codex exec banner before selecting
// command records. A partial banner stays plain text, so an arbitrary mention of
// Codex cannot suppress the ordinary scanner. The returned slice keeps physical
// line indexes, including the prompt and output lines that are never scanned.
func codexExecLines(lines []string) []*codexLine {
	i := 0
	if len(lines) > 0 && strings.HasPrefix(lines[0], "lane worktree: ") {
		i++
	}
	if i >= len(lines) || !strings.HasPrefix(lines[i], "OpenAI Codex v") {
		return nil
	}
	i++
	if i >= len(lines) || lines[i] != "--------" {
		return nil
	}
	i++
	if i >= len(lines) || !strings.HasPrefix(lines[i], "workdir: ") {
		return nil
	}
	workdir := strings.TrimPrefix(lines[i], "workdir: ")
	for i < len(lines) && lines[i] != "--------" {
		i++
	}
	if i+1 >= len(lines) || lines[i+1] != "user" {
		return nil
	}
	i += 2
	out := make([]*codexLine, len(lines))
	// The prompt ends at the first assistant section or command record. Some
	// sessions run a command before emitting any prose or thinking section.
	for i < len(lines) && lines[i] != "codex" && lines[i] != "thinking" && !codexExecRecord(lines, i) {
		i++
	}
	for ; i < len(lines); i++ {
		if !codexExecRecord(lines, i) {
			continue
		}
		start := i + 1
		end := start
		var quote byte
		escaped, suffix := false, -1
		// A record is '<command> in <cwd>'. The shell's quoted argument may
		// span physical lines; keep it whole for the existing shell readers.
		for end < len(lines) {
			for pos := 0; pos < len(lines[end]); pos++ {
				c := lines[end][pos]
				if escaped {
					escaped = false
				} else if c == '\\' && quote != '\'' {
					escaped = true
				} else if quote != 0 {
					if c == quote {
						quote = 0
					}
				} else if c == '\'' || c == '"' {
					quote = c
				} else if strings.HasPrefix(lines[end][pos:], " in ") {
					suffix = pos
					break
				}
			}
			if suffix >= 0 {
				break
			}
			// A backslash before the physical newline escapes that newline.
			escaped = false
			end++
		}
		if end == len(lines) {
			// An unfinished command record must still be checked, fail closed.
			end = len(lines) - 1
		}
		parts := append([]string(nil), lines[start:end+1]...)
		if suffix >= 0 {
			parts[len(parts)-1] = parts[len(parts)-1][:suffix]
		}
		command := strings.Join(parts, "\n")
		path, words := transcriptPathText(command)
		cwd := workdir
		if suffix >= 0 {
			cwd = lines[end][suffix+len(" in "):]
		}
		out[start] = &codexLine{command: transcriptCommandText(command, true), path: path, source: command, shell: true, cwd: &cwd, words: words}
		i = end
	}
	return out
}

func codexExecRecord(lines []string, i int) bool {
	return lines[i] == "exec" && i+1 < len(lines) && shellWrapperRe.FindStringIndex(lines[i+1]) != nil
}
