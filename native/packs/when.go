package packs

import (
	"fmt"
	"strings"
	"unicode"
)

// Grammar: or := and { '||' and }; and := unary { '&&' unary };
// unary := '!' unary | '(' or ')' | flag | 'always'. No evaluation is skipped:
// unknown flags and malformed expressions are refused even in dead branches.
type expression struct {
	tokens []string
	pos    int
	flags  Flags
}

func eval(source string, flags Flags) (bool, error) {
	var tokens []string
	for i := 0; i < len(source); {
		c := source[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
			continue
		}
		if strings.ContainsRune("!()", rune(c)) {
			tokens = append(tokens, string(c))
			i++
			continue
		}
		if i+1 < len(source) && (source[i:i+2] == "&&" || source[i:i+2] == "||") {
			tokens = append(tokens, source[i:i+2])
			i += 2
			continue
		}
		if c == '_' || c >= 'a' && c <= 'z' {
			j := i + 1
			for j < len(source) && (unicode.IsLower(rune(source[j])) || source[j] == '_' || source[j] >= '0' && source[j] <= '9') {
				j++
			}
			tokens = append(tokens, source[i:j])
			i = j
			continue
		}
		return false, fmt.Errorf("invalid expression character %q", c)
	}
	e := expression{tokens: tokens, flags: flags}
	v, err := e.or()
	if err != nil {
		return false, err
	}
	if e.pos != len(tokens) {
		return false, fmt.Errorf("unexpected token %q", tokens[e.pos])
	}
	return v, nil
}
func (e *expression) take(token string) bool {
	if e.pos < len(e.tokens) && e.tokens[e.pos] == token {
		e.pos++
		return true
	}
	return false
}
func (e *expression) or() (bool, error) {
	v, err := e.and()
	if err != nil {
		return false, err
	}
	for e.take("||") {
		w, err := e.and()
		if err != nil {
			return false, err
		}
		v = v || w
	}
	return v, nil
}
func (e *expression) and() (bool, error) {
	v, err := e.unary()
	if err != nil {
		return false, err
	}
	for e.take("&&") {
		w, err := e.unary()
		if err != nil {
			return false, err
		}
		v = v && w
	}
	return v, nil
}
func (e *expression) unary() (bool, error) {
	if e.take("!") {
		v, err := e.unary()
		return !v, err
	}
	if e.take("(") {
		v, err := e.or()
		if err != nil {
			return false, err
		}
		if !e.take(")") {
			return false, fmt.Errorf("missing closing parenthesis")
		}
		return v, nil
	}
	if e.pos == len(e.tokens) {
		return false, fmt.Errorf("expected flag or always")
	}
	token := e.tokens[e.pos]
	e.pos++
	if token == "always" {
		return true, nil
	}
	if !knownFlags[token] {
		return false, fmt.Errorf("unknown flag %q", token)
	}
	return e.flags[token], nil
}
