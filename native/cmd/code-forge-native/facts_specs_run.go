package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/contextpack"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func fcRememberSpecs(p *fcPlan, sheet string) error {
	if p.run == nil {
		return nil
	}
	if _, err := state.ReadRun(p.home, *p.run); err != nil {
		var missing *state.Error
		if errors.As(err, &missing) && missing.Code == "no-run" {
			return nil
		}
		return err
	}
	facts, err := filepath.Rel(p.project, p.outPath)
	if err != nil {
		return err
	}
	source, err := filepath.Rel(p.project, p.briefPath)
	if err != nil {
		return err
	}
	for _, path := range []string{facts, source} {
		if path == ".." || strings.HasPrefix(path, "../") {
			return fmt.Errorf("Specs pointers must stay inside the project")
		}
	}
	specs, errs, _ := planReadSpecs(sheet)
	if len(errs) > 0 {
		return fmt.Errorf("invalid facts Specs: %s", strings.Join(errs, "; "))
	}
	ids := []any{}
	for _, spec := range specs {
		ids = append(ids, spec.id)
	}
	ref := ledger.Object{{Key: "facts_file", Value: filepath.ToSlash(facts)}, {Key: "facts_sha256", Value: fmt.Sprintf("%x", sha256.Sum256([]byte(sheet)))}, {Key: "source_file", Value: filepath.ToSlash(source)}, {Key: "source_sha256", Value: fmt.Sprintf("%x", sha256.Sum256(p.brief))}, {Key: "ids", Value: ids}}
	if _, err := state.WriteSigned(p.home, *p.run, ledger.Object{{Key: "event", Value: "facts.specs"}, {Key: "specs", Value: ref}}); err != nil {
		return err
	}
	return state.UpdateRun(p.home, *p.run, func(record *ledger.Object) error { record.Set("specs", ref); return nil })
}

// Existing standard facts outputs are attached before either auto or explicit
// mode starts. Legacy sheets without Specs keep the old mode behavior.
func runTaskSpecs(cfg map[string]any, root, task string) (ledger.Object, error) {
	source := runResolve(root, task)
	brief, err := os.ReadFile(source)
	if err != nil {
		return nil, nil
	}
	plans := "plans"
	if p, ok := cfg["project"].(map[string]any); ok {
		if dir, ok := p["plans_dir"].(string); ok && dir != "" {
			plans = dir
		}
	}
	stem := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source)) + ".facts.md"
	for _, file := range []string{filepath.Join(root, plans, stem), filepath.Join(filepath.Dir(source), stem)} {
		raw, err := os.ReadFile(file)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		specs, errs, present := planReadSpecs(string(raw))
		if !present {
			continue
		}
		if len(errs) > 0 {
			return nil, fmt.Errorf("facts Specs invalid; rebuild facts")
		}
		sheet, ok := parseSheet(string(raw))
		if !ok || sheet.briefSha != fmt.Sprintf("%x", sha256.Sum256(brief)) {
			return nil, fmt.Errorf("facts Specs source changed; rebuild facts")
		}
		ids := []any{}
		for _, spec := range specs {
			if !bytes.Contains(brief, []byte(spec.quote)) {
				return nil, fmt.Errorf("facts Specs %s is not in source; rebuild facts", spec.id)
			}
			ids = append(ids, spec.id)
		}
		factsRel, err := filepath.Rel(root, file)
		if err != nil {
			return nil, err
		}
		sourceRel, err := filepath.Rel(root, source)
		if err != nil {
			return nil, err
		}
		ref := ledger.Object{{Key: "facts_file", Value: filepath.ToSlash(factsRel)}, {Key: "facts_sha256", Value: fmt.Sprintf("%x", sha256.Sum256(raw))}, {Key: "source_file", Value: filepath.ToSlash(sourceRel)}, {Key: "source_sha256", Value: sheet.briefSha}, {Key: "ids", Value: ids}}
		if _, err := contextpack.SpecLines(root, ref); err != nil {
			return nil, err
		}
		return ref, nil
	}
	return nil, nil
}
