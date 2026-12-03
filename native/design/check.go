package design

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Problem struct {
	Code    string `json:"code"`
	File    string `json:"file"`
	Message string `json:"message"`
}
type ScreenStatus struct {
	Item
	Approved bool       `json:"approved"`
	Stale    bool       `json:"stale"`
	LockHash string     `json:"lockHash"`
	Files    []FileHash `json:"files"`
}
type Report struct {
	OK          bool           `json:"ok"`
	Problems    []Problem      `json:"problems"`
	Warnings    []Problem      `json:"warnings"`
	Screens     []ScreenStatus `json:"screens"`
	Directions  []Item         `json:"directions"`
	AllApproved bool           `json:"allApproved"`
	InputHash   string         `json:"inputHash"`
}

// Outcome uses the existing outcome schema; file paths are project-relative.
type Outcome struct {
	Skill      string         `json:"skill"`
	Version    string         `json:"version,omitempty"`
	Request    string         `json:"request,omitempty"`
	Status     string         `json:"status"`
	ApprovedBy *string        `json:"approved_by,omitempty"`
	Artifact   *string        `json:"artifact,omitempty"`
	Files      []FileHash     `json:"files"`
	Decisions  []string       `json:"decisions,omitempty"`
	Checks     []OutcomeCheck `json:"checks,omitempty"`
	CostUSD    *float64       `json:"cost_usd,omitempty"`
	Minutes    *float64       `json:"minutes,omitempty"`
}
type OutcomeCheck struct {
	Name     string   `json:"name"`
	Result   string   `json:"result"`
	Detail   []string `json:"detail,omitempty"`
	Evidence string   `json:"evidence,omitempty"`
}

func ReadOutcome(root string) (*Outcome, error) {
	var o Outcome
	if err := ReadJSON(root, "outcome.json", &o); err != nil {
		return nil, err
	}
	if o.Skill == "" || o.Files == nil || o.Status != "draft" && o.Status != "approved" && o.Status != "blocked" && o.Status != "failed" {
		return nil, fmt.Errorf("outcome.json: invalid outcome contract")
	}
	seen := map[string]bool{}
	for _, file := range o.Files {
		if !strings.HasPrefix(file.Path, "design/") || path.Clean(file.Path) != file.Path || strings.ContainsAny(file.Path, "\\:") || seen[file.Path] || o.Status == "approved" && len(file.SHA256) != 64 {
			return nil, fmt.Errorf("outcome.json: invalid or duplicate file %q", file.Path)
		}
		seen[file.Path] = true
	}
	for _, check := range o.Checks {
		if check.Name == "" || check.Result != "pass" && check.Result != "fail" && check.Result != "warn" {
			return nil, fmt.Errorf("outcome.json: invalid check")
		}
	}
	return &o, nil
}

// Check is read-only. Warnings (currently missing dark rules) do not fail it.
func Check(root string) Report {
	r := Report{Problems: []Problem{}, Warnings: []Problem{}, Screens: []ScreenStatus{}, Directions: []Item{}}
	add := func(code, file, message string) {
		r.Problems = append(r.Problems, Problem{Code: code, File: file, Message: message})
	}
	if info, err := os.Lstat(root); err == nil && info.Mode()&os.ModeSymlink != 0 {
		add("portability", ".", "design/ must not be a symlink")
		return r
	}
	p, err := Load(root)
	if err != nil {
		add("manifest", "design.json", err.Error())
		return r
	}
	scope := map[string]bool{}
	for _, id := range p.Manifest.Scope {
		scope[id] = true
	}
	discovered := map[string]bool{}
	for _, item := range p.Items {
		discovered[item.File] = true
	}
	for id, s := range p.Screens {
		if !scope[id] {
			add("sync", "screens/"+id, "screen is absent from design.json.scope")
		}
		for _, v := range s.Versions {
			file := "screens/" + id + "/" + v.File
			if !discovered[file] {
				add("sync", file, "manifest version file is missing")
			}
		}
	}
	for _, id := range p.Manifest.Scope {
		s, ok := p.Screens[id]
		if !ok || len(s.Versions) == 0 {
			add("scope", id, "scope screen has no design")
		}
	}
	var outcome *Outcome
	if _, err := os.Lstat(filepath.Join(root, "outcome.json")); err == nil {
		outcome, err = ReadOutcome(root)
		if err != nil {
			add("outcome", "outcome.json", err.Error())
		}
	}
	approved := map[string]string{}
	outcomeOK := outcome != nil && outcome.Status == "approved" && outcome.ApprovedBy != nil && *outcome.ApprovedBy == "owner"
	if outcome != nil && outcome.Status == "approved" {
		for _, check := range outcome.Checks {
			if check.Result == "fail" {
				outcomeOK = false
				add("outcome", "outcome.json", "outcome has a failed check")
			}
		}
		for _, entry := range outcome.Files {
			rel := strings.TrimPrefix(entry.Path, "design/")
			hashes, _, err := HashFiles(root, []string{rel})
			if err != nil {
				add("approval", rel, err.Error())
			} else if hashes[0].SHA256 != entry.SHA256 {
				add("approval", rel, "approved file sha256 changed")
			} else {
				approved[rel] = entry.SHA256
			}
		}
	}
	for _, item := range p.Items {
		if strings.HasPrefix(item.Ref, "direction:") {
			r.Directions = append(r.Directions, item)
		} else if item.Tradeoff == "" {
			add("sync", item.File, "discovered version is absent from screen.json")
		}
		files, err := LinkedFiles(root, item.File)
		if err != nil {
			add("portability", item.File, err.Error())
			if !strings.HasPrefix(item.Ref, "direction:") {
				r.Screens = append(r.Screens, ScreenStatus{Item: item, Files: []FileHash{}})
			}
			continue
		}
		hashes, lock, err := HashFiles(root, files)
		if err != nil {
			add("hash", item.File, err.Error())
			continue
		}
		if strings.HasPrefix(item.Ref, "direction:") {
			continue
		}
		status := ScreenStatus{Item: item, LockHash: lock, Files: hashes, Approved: outcomeOK}
		hasScreen := false
		if outcome != nil && outcome.Status == "approved" {
			for _, entry := range outcome.Files {
				hasScreen = hasScreen || entry.Path == "design/"+item.File
			}
		}
		dark := false
		for _, entry := range hashes {
			if approved[entry.Path] != entry.SHA256 {
				status.Approved = false
			}
			data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(entry.Path)))
			dark = dark || darkRule.Match(data)
		}
		status.Stale = hasScreen && !status.Approved
		r.Screens = append(r.Screens, status)
		if !dark {
			r.Warnings = append(r.Warnings, Problem{Code: "dark", File: item.File, Message: "screen has no dark rules"})
		}
		if hasScreen && !status.Approved {
			add("approval", item.File, "screen approval is stale or its linked files are not locked")
		}
	}
	// Lint standalone HTML/CSS as well as links reachable from artboards.
	_ = filepath.WalkDir(root, func(file string, d os.DirEntry, walkErr error) error {
		rel, _ := filepath.Rel(root, file)
		rel = filepath.ToSlash(rel)
		if walkErr != nil {
			add("portability", rel, walkErr.Error())
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if rel == "index.html" {
			return nil
		}
		if ext := strings.ToLower(path.Ext(rel)); ext == ".html" || ext == ".css" || ext == ".svg" {
			if _, err := LinkedFiles(root, rel); err != nil {
				add("portability", rel, err.Error())
			}
		}
		return nil
	})
	r.Problems = append(r.Problems, ReviewedProblems(root)...)
	r.InputHash, err = InputHash(root)
	if err != nil {
		add("input-hash", ".", err.Error())
	} else if err := checkGallery(root, r.InputHash); err != nil {
		add("gallery", "index.html", err.Error())
	}
	r.AllApproved = len(p.Manifest.Scope) > 0
	for _, id := range p.Manifest.Scope {
		found := false
		for _, s := range r.Screens {
			screen, _, _ := ParseScreenRef(s.Ref)
			if screen == id && s.Approved {
				found = true
			}
		}
		r.AllApproved = r.AllApproved && found
	}
	if len(r.Problems) > 0 {
		r.AllApproved = false
	}
	sort.Slice(r.Problems, func(i, j int) bool {
		a, b := r.Problems[i], r.Problems[j]
		return a.File+"\x00"+a.Code+"\x00"+a.Message < b.File+"\x00"+b.Code+"\x00"+b.Message
	})
	r.OK = len(r.Problems) == 0
	return r
}

var darkRule = regexp.MustCompile(`(?i)(prefers-color-scheme\s*:\s*dark|\[\s*data-theme\s*=\s*['"]?dark['"]?\s*\]|color-scheme\s*:\s*light\s+dark)`)
