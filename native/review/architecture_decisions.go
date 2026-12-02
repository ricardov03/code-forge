package review

import (
	"fmt"
	"github.com/ricardov03/code-forge/native/architecture"
	"github.com/ricardov03/code-forge/native/ledger"
)

func architectureReviewContext(in Input) (Input, error) {
	p, err := architecture.Optional(in.RepoRoot, in.Cfg)
	if err != nil {
		return in, &PacketError{Code: "architecture", Message: err.Error()}
	}
	if p != nil {
		in.FactsExcerpt = p.Section() + "\n" + in.FactsExcerpt
	}
	return in, nil
}
func architectureFindingVerdict(in Input, answer ledger.Object) error {
	found, _ := answer.Get("findings").([]any)
	referenced := false
	for _, v := range found {
		f := asObject(v)
		referenced = referenced || f.Get("decision") != nil || f.Get("category") == "architecture"
	}
	if !referenced {
		return nil
	}
	p, err := architecture.Optional(in.RepoRoot, in.Cfg)
	if err != nil {
		return err
	}
	ids := map[string]bool{}
	if p != nil {
		for _, d := range p.Decisions {
			ids[d.ID] = true
		}
	}
	for _, v := range found {
		f := asObject(v)
		id, _ := f.Get("decision").(string)
		if id != "" || f.Get("category") == "architecture" {
			if !ids[id] {
				return fmt.Errorf("unknown architecture decision %s", id)
			}
		}
	}
	return nil
}
