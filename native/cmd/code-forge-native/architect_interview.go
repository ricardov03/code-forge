package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/archdoc"
	"github.com/ricardov03/code-forge/native/gates"
	"gopkg.in/yaml.v3"
)

type architectAnswers struct {
	Product  string `yaml:"product"`
	Backend  string `yaml:"backend"`
	Frontend string `yaml:"frontend"`
	UI       struct {
		Library string `yaml:"library"`
		Mode    string `yaml:"mode"`
		Tokens  string `yaml:"tokens"`
	} `yaml:"ui"`
	Domain struct {
		Money       *bool    `yaml:"money"`
		MultiTenant *bool    `yaml:"multi_tenant"`
		Locks       *bool    `yaml:"locks"`
		MobileAPI   *bool    `yaml:"mobile_api"`
		Auth        *bool    `yaml:"auth"`
		Search      *bool    `yaml:"search"`
		Files       *bool    `yaml:"files"`
		Realtime    *bool    `yaml:"realtime"`
		I18n        []string `yaml:"i18n"`
		Audit       *bool    `yaml:"audit"`
	} `yaml:"domain"`
	TestDB         string `yaml:"test_db"`
	StaticAnalysis string `yaml:"static_analysis"`
}

func architectBackend(root string) string {
	// Reuse init's profile detection; the manifest supplies the version even
	// before dependencies or artisan have been installed.
	profile := initProofProfile(gates.Detect(root).Stack, root)
	data, _ := os.ReadFile(filepath.Join(root, "composer.json"))
	var composer struct {
		Require map[string]string `json:"require"`
	}
	if json.Unmarshal(data, &composer) == nil {
		if version := composer.Require["laravel/framework"]; version != "" {
			return "Laravel " + version
		}
		if version := composer.Require["php"]; version != "" {
			return "PHP " + version
		}
	}
	return profile
}

func architectInterview(args []string) (func(io.Writer, io.Writer) int, handoverReason, bool) {
	return func(out, errOut io.Writer) int {
		flags, pos, problem := nodeFlags(args, []string{"json", "update"}, []string{"answers"})
		if problem != "" || len(pos) != 0 {
			fmt.Fprint(errOut, architectUsage)
			return 2
		}
		_, update := flags["update"]
		root := physicalCwd()
		path := filepath.Join(root, archdoc.DefaultFile)
		original, readErr := os.ReadFile(path)
		if readErr == nil && !update {
			fmt.Fprintln(errOut, "architecture exists; use --update")
			return 1
		}
		if readErr != nil && !os.IsNotExist(readErr) {
			fmt.Fprintln(errOut, readErr)
			return 1
		}
		var answers architectAnswers
		if file, ok := flags["answers"]; ok {
			var err error
			answers, err = architectReadAnswers(root, file)
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 2
			}
		} else {
			env, ok := initWizOpen()
			if !ok {
				fmt.Fprint(errOut, architectUsage)
				return 2
			}
			var err error
			answers, err = architectPrompt(env, architectBackend(root))
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 1
			}
		}
		rows := architectChoices(answers, architectBackend(root), update && readErr == nil)
		text, err := architectMerge(string(original), rows)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		parsed, err := archdoc.Parse(text)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		if readErr != nil {
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 1
			}
			_, writeErr := io.WriteString(f, text)
			closeErr := f.Close()
			if writeErr != nil || closeErr != nil {
				fmt.Fprintln(errOut, "could not write architecture file")
				return 1
			}
		} else {
			// Write atomically after validation; do not lose the original on failure.
			f, err := os.CreateTemp(filepath.Dir(path), ".architecture-*")
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 1
			}
			defer os.Remove(f.Name())
			_, err = io.WriteString(f, text)
			closeErr := f.Close()
			if err == nil {
				err = closeErr
			}
			if err == nil {
				err = os.Chmod(f.Name(), 0644)
			}
			if err == nil {
				err = os.Rename(f.Name(), path)
			}
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 1
			}
		}
		if _, jsonOut := flags["json"]; jsonOut {
			return architectJSON(out, parsed)
		}
		fmt.Fprintln(out, "wrote "+archdoc.DefaultFile)
		return 0
	}, 0, true
}

func architectPrompt(env initWizEnv, backend string) (architectAnswers, error) {
	a := architectAnswers{}
	u := &initWizUI{env: env, term: &initWizTerm{in: env.in, out: env.out, cols: env.cols, rows: env.rows}}
	ask := func(label, initial string) (string, error) {
		answer, ok := u.text(label+" (recommended: "+initial+")", initial)
		if !ok {
			return "", fmt.Errorf("interview cancelled; nothing written")
		}
		return answer, nil
	}
	var err error
	for _, q := range []struct {
		label, initial string
		dest           *string
	}{
		{"Product shape", "web app", &a.Product}, {"Backend and version", backend, &a.Backend}, {"Frontend", "none", &a.Frontend},
		{"UI library", "native", &a.UI.Library}, {"UI mode", "styled", &a.UI.Mode}, {"Design tokens file", "design/tokens.css", &a.UI.Tokens},
	} {
		if *q.dest, err = ask(q.label, q.initial); err != nil {
			return a, err
		}
	}
	for _, q := range []struct {
		label string
		dest  **bool
	}{
		{"Money", &a.Domain.Money}, {"Multi-tenant", &a.Domain.MultiTenant}, {"Locks", &a.Domain.Locks}, {"Mobile/API client", &a.Domain.MobileAPI}, {"Auth", &a.Domain.Auth},
		{"Search", &a.Domain.Search}, {"Files", &a.Domain.Files}, {"Realtime", &a.Domain.Realtime}, {"Audit trail", &a.Domain.Audit},
	} {
		value, ok := u.confirm(q.label+"? (recommended: no)", false)
		if !ok {
			return a, fmt.Errorf("interview cancelled; nothing written")
		}
		v := value
		*q.dest = &v
	}
	languages, e := ask("i18n languages (comma separated)", "none")
	if e != nil {
		return a, e
	}
	if languages != "none" {
		a.Domain.I18n = initWizCSV(languages)
	}
	if a.TestDB, err = ask("Test DB", "production engine"); err != nil {
		return a, err
	}
	analysis := "project default"
	if strings.Contains(strings.ToLower(a.Backend), "php") || strings.Contains(strings.ToLower(a.Backend), "laravel") {
		analysis = "PHPStan level 6; no baseline"
	}
	if a.StaticAnalysis, err = ask("Static analysis (PHP is fixed at level 6, no baseline)", analysis); err != nil {
		return a, err
	}
	return a, nil
}

func architectChoices(a architectAnswers, backend string, partial bool) []archdoc.Decision {
	rows := []archdoc.Decision{}
	add := func(area, key, value, defaultValue string, pinned bool) {
		if value == "" {
			if partial {
				return
			}
			value = defaultValue
		}
		rows = append(rows, archdoc.Decision{Area: area, Decision: key, Choice: value, Date: time.Now().Format("2006-01-02"), Status: "accepted", Why: "architecture interview", DoNotRevisit: pinned})
	}
	add("Product", "product", a.Product, "web app", false)
	add("Stack", "backend", a.Backend, backend, false)
	add("Stack", "frontend", a.Frontend, "none", false)
	add("UI", "UI library", a.UI.Library, "native", false)
	add("UI", "UI mode", a.UI.Mode, "styled", false)
	add("UI", "design tokens", a.UI.Tokens, "design/tokens.css", false)
	flag := func(key string, value *bool, yes string, pinned bool) {
		if value == nil && partial {
			return
		}
		choice := "none"
		if value != nil && *value {
			choice = yes
		}
		add("Domain", key, choice, "none", pinned)
	}
	flag("money", a.Domain.Money, "brick/money; integer minor units and currency; backend formatting", true)
	flag("tenant", a.Domain.MultiTenant, "TenantContext seam; cross-tenant tests", true)
	flag("auth", a.Domain.Auth, "explicit authorization boundary; token expiry", true)
	flag("mobile/API", a.Domain.MobileAPI, "versioned API contract; idempotency", false)
	flag("locks", a.Domain.Locks, "production engine locking semantics", false)
	flag("search", a.Domain.Search, "search index", false)
	flag("files", a.Domain.Files, "validated private file storage", false)
	flag("realtime", a.Domain.Realtime, "authenticated channels", false)
	flag("audit", a.Domain.Audit, "durable activity log", false)
	if a.Domain.I18n != nil || !partial {
		add("Domain", "i18n", strings.Join(a.Domain.I18n, ", "), "none", false)
	}
	if !partial {
		add("Data", "migrations", "reviewed reversible migrations; preserve durable history", "", true)
	}
	add("Testing", "test DB", a.TestDB, "production engine", false)
	php := strings.Contains(strings.ToLower(backend+" "+a.Backend), "laravel") || strings.Contains(strings.ToLower(backend+" "+a.Backend), "php")
	if php && (!partial || a.StaticAnalysis != "") {
		a.StaticAnalysis = "PHPStan level 6; no baseline"
	}
	add("Testing", "static analysis", a.StaticAnalysis, "project default", false)
	return rows
}

func architectMerge(original string, desired []archdoc.Decision) (string, error) {
	text := original
	old := []archdoc.Decision{}
	if original != "" {
		var err error
		old, err = archdoc.Parse(original)
		if err != nil {
			return "", err
		}
	}
	maxID := 0
	for _, d := range old {
		n, _ := strconv.Atoi(strings.TrimPrefix(d.ID, "A"))
		if n > maxID {
			maxID = n
		}
	}
	lines := strings.Split(strings.TrimSuffix(original, "\n"), "\n")
	fresh := []archdoc.Decision{}
	for _, d := range desired {
		var previous *archdoc.Decision
		for i := range old {
			if old[i].Area == d.Area && old[i].Decision == d.Decision && old[i].Status == "accepted" {
				previous = &old[i]
			}
		}
		if previous != nil && previous.Choice == d.Choice {
			continue
		}
		maxID++
		d.ID = fmt.Sprintf("A%d", maxID)
		if previous != nil {
			cells := archdoc.Cells(lines[previous.Line-1])
			header := []string{}
			for i := previous.Line - 2; i >= 0; i-- {
				c := archdoc.Cells(lines[i])
				if len(c) > 0 && strings.EqualFold(c[0], "id") {
					header = c
					break
				}
			}
			for i, key := range header {
				if strings.EqualFold(key, "status") {
					cells[i] = "superseded by " + d.ID
				}
			}
			lines[previous.Line-1] = architectTableRow(cells)
		}
		fresh = append(fresh, d)
	}
	if original == "" {
		text = "# Architecture\n"
	} else {
		text = strings.Join(lines, "\n") + "\n"
	}
	// One compact table per area keeps a fresh interview below 80 lines.
	areas := []string{}
	for _, d := range fresh {
		if !initHas(areas, d.Area) {
			areas = append(areas, d.Area)
		}
	}
	for _, area := range areas {
		text += "\n## " + area + "\n| id | decision | choice | date | status | why | revisit |\n|---|---|---|---|---|---|---|\n"
		for _, d := range fresh {
			if d.Area == area {
				revisit := "yes"
				if d.DoNotRevisit {
					revisit = "no"
				}
				text += architectTableRow([]string{d.ID, d.Decision, d.Choice, d.Date, "accepted", d.Why, revisit}) + "\n"
			}
		}
	}
	if original == "" {
		text += "\n## Commands\n- validate: code-forge architect check\n"
	}
	if _, err := archdoc.Parse(text); err != nil {
		return "", err
	}
	return text, nil
}

func architectTableRow(cells []string) string {
	escaped := make([]string, len(cells))
	for i, c := range cells {
		escaped[i] = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(c, "\r", " "), "\n", " "), "|", "\\|")
	}
	return "| " + strings.Join(escaped, " | ") + " |"
}

func architectReadAnswers(root, file string) (architectAnswers, error) {
	var a architectAnswers
	if !filepath.IsAbs(file) {
		file = filepath.Join(root, file)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return a, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&a); err != nil {
		return a, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return a, fmt.Errorf("answers must contain one YAML document")
	}
	return a, nil
}
