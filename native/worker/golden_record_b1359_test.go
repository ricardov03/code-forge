package worker

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

// b1359Record replaces only the explicitly named Go outputs. Inputs and
// historical Node-only fields retain their source order and encoding.
func b1359Record(t *testing.T, file string, path []string, fields ledger.Object) bool {
	t.Helper()
	out := os.Getenv("CODE_FORGE_GOLDEN_OUT")
	if out == "" {
		return false
	}
	source := filepath.Join("testdata", file)
	dest := filepath.Join(out, "native", "worker", source)
	if file == "b514_engine_golden.json" {
		source = filepath.Join("..", "review", "testdata", file)
		dest = filepath.Join(out, "native", "review", "testdata", file)
	}
	data, err := os.ReadFile(dest)
	if os.IsNotExist(err) {
		data, err = os.ReadFile(source)
	}
	if err != nil {
		t.Fatal(err)
	}
	data = b1359Update(t, data, path, fields)
	if err := b1359WriteGolden(dest, data); err != nil {
		t.Fatal(err)
	}
	return true
}

func b1359Order(old, next any) any {
	switch v := next.(type) {
	case ledger.Object:
		prior, _ := old.(ledger.Object)
		ordered := ledger.Object{}
		for _, f := range prior {
			for _, n := range v {
				if n.Key == f.Key {
					ordered.Set(n.Key, b1359Order(f.Value, n.Value))
					break
				}
			}
		}
		for _, n := range v {
			found := false
			for _, f := range ordered {
				found = found || f.Key == n.Key
			}
			if !found {
				ordered.Set(n.Key, n.Value)
			}
		}
		return ordered
	case []any:
		prior, _ := old.([]any)
		for i := range v {
			if i < len(prior) {
				v[i] = b1359Order(prior[i], v[i])
			}
		}
	}
	return next
}

// The shared replay calls sameJSON once per output and ends each step with
// load. Keep its recorder here, beside that comparison helper, so the
// normal replay and its assertions remain unchanged when recording is off.
type b1359Replay struct {
	file       string
	scenarios  map[string]ledger.Object
	steps      map[string]int
	overridden map[string]bool
}

var b1359Replays = map[string]*b1359Replay{}

func b1359Register(t *testing.T, file string, scenarios []ledger.Object) {
	if os.Getenv("CODE_FORGE_GOLDEN_OUT") == "" || !strings.HasSuffix(file, "_golden.json") {
		return
	}
	r := &b1359Replay{file: file, scenarios: map[string]ledger.Object{}, steps: map[string]int{}, overridden: map[string]bool{}}
	for _, sc := range scenarios {
		name, _ := sc.Get("name").(string)
		r.scenarios[strings.ReplaceAll(name, " ", "_")] = sc
	}
	if file == "b533_jev_golden.json" {
		data, err := os.ReadFile("testdata/b1333_jev_recheck.json")
		if err != nil {
			t.Fatal(err)
		}
		updates, err := ledger.DecodeObject(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range updates {
			r.overridden[f.Key] = true
		}
	}
	b1359Replays[t.Name()] = r
	t.Cleanup(func() { delete(b1359Replays, t.Name()) })
}

func b1359Comparison(t *testing.T, what string, got any) bool {
	if os.Getenv("CODE_FORGE_GOLDEN_OUT") == "" {
		return false
	}
	for parent, r := range b1359Replays {
		if !strings.HasPrefix(t.Name(), parent+"/") {
			continue
		}
		sc := r.scenarios[strings.TrimPrefix(t.Name(), parent+"/")]
		if sc == nil {
			continue
		}
		i := r.steps[t.Name()]
		if what == "load" {
			r.steps[t.Name()] = i + 1
		}
		steps, _ := sc.Get("steps").([]any)
		if i >= len(steps) {
			t.Fatalf("%s: recording step %d of %d", r.file, i, len(steps))
		}
		if r.overridden[sc.Get("name").(string)] && i == 3 {
			return false
		} // B1333 replaces this historical Node step.
		st := steps[i].(ledger.Object)
		step, _ := st.Get("step").(ledger.Object)
		if what == "rows" && step.Get("op") == "row" {
			return false
		} // Explicit signed input rows.
		key := what
		if what == "work dir" {
			key = "wd"
		}
		path := []string{sc.Get("name").(string), "steps", strconv.Itoa(i)}
		if what == "jev asks" {
			path = append(path, "step")
			key = "asked"
		}
		switch what {
		case "outcome", "rows", "files", "load", "work dir", "spawns", "jev asks":
			return b1359Record(t, r.file, path, ledger.Object{{Key: key, Value: got}})
		}
	}
	return false
}

// JSON held inside a string retains the recording's insertion order too.
func b1359JSONString(t *testing.T, prior string, value any) string {
	t.Helper()
	old, err := ledger.DecodeValue([]byte(prior))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ledger.Stringify(value, false)
	if err != nil {
		t.Fatal(err)
	}
	next, err := ledger.DecodeValue(raw)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = ledger.Stringify(b1359Order(old, next), false)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Replace only output value spans. Equal values retain their exact original
// bytes, including the mixed indentation in the historical recordings.
type b1359Part struct {
	key        string
	raw        []byte
	start, end int
}

func b1359Parts(t *testing.T, data []byte) []b1359Part {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	token, err := dec.Token()
	if err != nil {
		t.Fatal(err)
	}
	delim, ok := token.(json.Delim)
	if !ok || (delim != '{' && delim != '[') {
		t.Fatal("golden path is not a container")
	}
	parts := []b1359Part{}
	for i := 0; dec.More(); i++ {
		key := strconv.Itoa(i)
		if delim == '{' {
			tok, err := dec.Token()
			if err != nil {
				t.Fatal(err)
			}
			key = tok.(string)
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			t.Fatal(err)
		}
		end := int(dec.InputOffset())
		parts = append(parts, b1359Part{key, raw, end - len(raw), end})
	}
	return parts
}
func b1359Splice(data []byte, p b1359Part, next []byte) []byte {
	out := make([]byte, 0, len(data)-len(p.raw)+len(next))
	out = append(out, data[:p.start]...)
	out = append(out, next...)
	return append(out, data[p.end:]...)
}
func b1359Render(t *testing.T, old []byte, value any, prefix string) []byte {
	t.Helper()
	prior, err := ledger.DecodeValue(old)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ledger.Stringify(value, false)
	if err != nil {
		t.Fatal(err)
	}
	next, err := ledger.DecodeValue(raw)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = ledger.Stringify(b1359Order(prior, next), false)
	if err != nil {
		t.Fatal(err)
	}
	compact, err := ledger.Stringify(prior, false)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(compact, raw) {
		return old
	}
	unit := " "
	for _, line := range strings.Split(string(old), "\n")[1:] {
		n := len(line) - len(strings.TrimLeft(line, " "))
		if n > len(prefix) {
			unit = line[len(prefix):n]
			break
		}
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, prefix, unit); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
func b1359Update(t *testing.T, data []byte, path []string, fields ledger.Object) []byte {
	t.Helper()
	if len(path) > 0 {
		for _, p := range b1359Parts(t, data) {
			match := p.key == path[0]
			if !match {
				if value, err := ledger.DecodeValue(p.raw); err == nil {
					if obj, ok := value.(ledger.Object); ok {
						match = obj.Get("name") == path[0]
					}
				}
			}
			if match {
				return b1359Splice(data, p, b1359Update(t, p.raw, path[1:], fields))
			}
		}
		t.Fatalf("missing golden output path %v", path)
	}
	for _, field := range fields {
		found := false
		for _, p := range b1359Parts(t, data) {
			if p.key == field.Key {
				start := bytes.LastIndexByte(data[:p.start], '\n') + 1
				line := string(data[start:p.start])
				prefix := line[:len(line)-len(strings.TrimLeft(line, " "))]
				data = b1359Splice(data, p, b1359Render(t, p.raw, field.Value, prefix))
				found = true
				break
			}
		}
		if !found {
			parts := b1359Parts(t, data)
			if len(parts) == 0 {
				obj, err := ledger.DecodeObject(data)
				if err != nil {
					t.Fatal(err)
				}
				obj.Set(field.Key, field.Value)
				data = b1359Render(t, data, obj, "")
				continue
			}
			first, last := parts[0], parts[len(parts)-1]
			lineStart := bytes.LastIndexByte(data[:first.start], '\n') + 1
			line := string(data[lineStart:first.start])
			prefix := line[:len(line)-len(strings.TrimLeft(line, " "))]
			separator := ", "
			if bytes.Contains(data, []byte("\n")) {
				separator = ",\n" + prefix
			}
			key, err := ledger.Stringify(field.Key, false)
			if err != nil {
				t.Fatal(err)
			}
			value := b1359Render(t, []byte("null"), field.Value, prefix)
			insertion := append([]byte(separator), key...)
			insertion = append(insertion, []byte(": ")...)
			insertion = append(insertion, value...)
			at := b1359Part{start: last.end, end: last.end}
			data = b1359Splice(data, at, insertion)
		}
	}
	return data
}

// b1359CheckRegen runs the real golden readers with recording enabled. The
// nested run completes all fixture cleanups before the output bytes are read.
func b1359CheckRegen(t *testing.T, files []string, replay func(*testing.T)) {
	t.Helper()
	// The cf-goldens command runs the original readers to produce fresh output.
	// Its record mode must allow bytes to differ from the committed baseline.
	if os.Getenv("CODE_FORGE_GOLDEN_OUT") != "" {
		t.Skip("regeneration self-check runs outside cf-goldens recording mode")
	}
	out := t.TempDir()
	t.Setenv("CODE_FORGE_GOLDEN_OUT", out)
	if !t.Run("regenerate", replay) {
		t.Fatal("golden replay failed")
	}
	for _, file := range files {
		source := filepath.Join("testdata", file)
		if strings.HasPrefix(file, "../") {
			source = file
		}
		want, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(out, "native", "worker", source)
		got, err := os.ReadFile(dest)
		if err != nil {
			t.Fatalf("%s: regenerated golden missing: %v", file, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("%s: regenerated bytes differ: got %d bytes, want %d", file, len(got), len(want))
		}
	}
}
