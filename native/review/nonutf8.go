package review

import (
	"encoding/base64"
	"strings"
	"unicode/utf8"

	"github.com/ricardov03/code-forge/native/ledger"
)

const nonUTF8Notice = `encoding: non-UTF-8 text; invalid bytes are escaped as \xHH and literal backslashes are doubled; line numbers refer to the real file.`

type loopContent struct {
	raw, text string
	escaped   bool
}

// reviewText replaces the old UTF-8 validation pass. Valid text is returned
// unchanged, without allocating or making another full-file pass.
func reviewText(raw string) (loopContent, error) {
	escaped := false
	for i := 0; i < len(raw); {
		if raw[i] == 0 {
			return loopContent{}, unsupported("the reviewed file is binary (NUL byte)")
		}
		if raw[i] < utf8.RuneSelf {
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(raw[i:])
		escaped = escaped || r == utf8.RuneError && n == 1
		i += n
	}
	text := raw
	if escaped {
		text = escapeReviewBytes(raw)
	}
	return loopContent{raw: raw, text: text, escaped: escaped}, nil
}

// Only the non-UTF-8 path needs this extra pass. Preserve valid Unicode,
// newlines and byte identity, including the distinction from literal \xff.
func escapeReviewBytes(raw string) string {
	const hex = "0123456789abcdef"
	var b strings.Builder
	for i := 0; i < len(raw); {
		r, n := utf8.DecodeRuneInString(raw[i:])
		if r == utf8.RuneError && n == 1 {
			b.WriteString(`\x`)
			b.WriteByte(hex[raw[i]>>4])
			b.WriteByte(hex[raw[i]&15])
		} else {
			if raw[i] == '\\' {
				b.WriteByte('\\')
			}
			b.WriteString(raw[i : i+n])
		}
		i += n
	}
	return b.String()
}

func saveReviewedContent(state *ledger.Object, content loopContent) {
	state.Set("reviewed_content", content.text)
	if content.escaped {
		state.Set("reviewed_content_base64", base64.StdEncoding.EncodeToString([]byte(content.raw)))
	} else if state.Get("reviewed_content_base64") != nil {
		state.Set("reviewed_content_base64", nil)
	}
}

func previousReviewedContent(state ledger.Object, text string) (string, error) {
	if encoded, ok := state.Get("reviewed_content_base64").(string); ok {
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return "", unsupported("invalid reviewed_content_base64")
		}
		return string(raw), nil
	}
	return text, nil
}
