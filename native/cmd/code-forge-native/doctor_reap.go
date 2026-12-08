package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worker"
)

var doctorLeakScan = func() worker.LeakScan { return worker.LeakScan{} }
var doctorReapTTY = stdinIsTerminal

func doctorLeakRows(home, cwd string) ([]doctorRow, []worker.LeakWorker, []string) {
	scan := doctorLeakScan()
	cfg, _ := config.LoadUnchecked(cwd)
	limit := worker.MaxIdleHours(cfg)
	var rows []doctorRow
	var victims []worker.LeakWorker
	for _, w := range scan.Workers(home) {
		old := false
		if limit > 0 {
			rec, err := state.ReadRun(home, w.Run)
			if err == nil {
				latest, err := time.Parse(time.RFC3339Nano, blockString(rec.Get("started_at")))
				if err == nil {
					project := blockString(rec.Get("project"))
					activity, readErr := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), project)
					for _, raw := range activity {
						r, ok := raw.(map[string]any)
						if !ok || r["run"] != w.Run || r["ticket"] == nil {
							continue
						}
						at, err := time.Parse(time.RFC3339Nano, blockString(r["ts"]))
						if err != nil {
							readErr = err
							break
						}
						if at.After(latest) {
							latest = at
						}
					}
					old = readErr == nil && time.Since(latest).Hours() >= limit
				}
			}
		}
		if !old && !w.Dead {
			continue
		}
		reason := "old (live owner; protected)"
		if w.Dead {
			reason = "orphan"
			victims = append(victims, w)
		}
		hint := " (--reap leaves this live-owner worker alone)"
		if w.Dead {
			hint = " (or code-forge doctor --reap)"
		}
		rows = append(rows, doctorRow{fmt.Sprintf("leak.worker.%d", w.Process.PID), "WARN", "worker cleanup",
			fmt.Sprintf("pid %d run %s age %s: %s; stop: kill -TERM %d%s", w.Process.PID, w.Run, w.Age.Round(time.Second), reason, w.Process.PID, hint)})
	}
	dirs := scan.StaleDirs(os.TempDir())
	for i, dir := range dirs {
		rows = append(rows, doctorRow{fmt.Sprintf("leak.dir.%d", i), "WARN", "leftover directory", dir + "; cleanup: code-forge doctor --reap --yes"})
	}
	return rows, victims, dirs
}

// prepareDoctor wraps the existing checks; --reap runs only the scoped cleanup
// plan, so refusing confirmation cannot start a probe worker or change anything.
func prepareDoctor(args []string) (func(io.Writer, io.Writer) int, handoverReason, bool) {
	flags, positional, message := doctorFlags(args)
	if message != "" || len(positional) != 0 {
		return prepareDoctorChecks(args)
	}
	if flags["yes"] == true && flags["reap"] != true {
		return func(_ io.Writer, err io.Writer) int { fmt.Fprintln(err, "doctor: --yes requires --reap"); return 2 }, 0, true
	}
	cwd := physicalCwd()
	if dir, ok := flags["cwd"].(string); ok {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cwd, dir)
		}
		cwd = filepath.Clean(dir)
	}
	if flags["reap"] == true {
		return func(out, errOut io.Writer) int {
			rows, victims, dirs := doctorLeakRows(os.Getenv("HOME"), cwd)
			if flags["json"] == true {
				fmt.Fprintln(out, doctorJSON(rows))
			} else {
				for _, r := range rows {
					fmt.Fprintf(out, "%-4s %s: %s\n", r.status, r.label, r.detail)
				}
			}
			if flags["yes"] != true {
				if !doctorReapTTY() {
					fmt.Fprintln(errOut, "doctor: --reap requires a terminal confirmation or --yes; nothing changed")
					return 1
				}
				fmt.Fprint(errOut, "Stop dead-owner code-forge workers and remove stale directories? (y/N) ")
				line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				if strings.ToLower(strings.TrimSpace(line)) != "y" {
					return 1
				}
			}
			scan := doctorLeakScan()
			code := 0
			for _, w := range victims {
				if err := scan.Stop(w); err != nil {
					fmt.Fprintln(errOut, "doctor:", err)
					code = 1
				}
			}
			for _, dir := range dirs {
				if err := scan.CleanDir(dir, false); err != nil {
					fmt.Fprintln(errOut, "doctor:", err)
					code = 1
				}
			}
			return code
		}, 0, true
	}
	checks, reason, ok := prepareDoctorChecks(args)
	if !ok || flags["quick"] == true {
		return checks, reason, ok
	}
	return func(out, errOut io.Writer) int {
		rows, _, _ := doctorLeakRows(os.Getenv("HOME"), cwd)
		if len(rows) == 0 {
			return checks(out, errOut)
		}
		if flags["json"] != true {
			code := checks(out, errOut)
			for _, r := range rows {
				fmt.Fprintf(out, "%-4s %s: %s\n", r.status, r.label, r.detail)
			}
			return code
		}
		var buf bytes.Buffer
		code := checks(&buf, errOut)
		obj, err := ledger.ParseObject(buf.Bytes())
		if err != nil {
			fmt.Fprint(out, buf.String())
			return code
		}
		list, _ := obj.Get("rows").([]any)
		for _, r := range rows {
			list = append(list, ledger.Object{{Key: "id", Value: r.id}, {Key: "status", Value: r.status}, {Key: "label", Value: r.label}, {Key: "detail", Value: r.detail}})
		}
		obj.Set("rows", list)
		counts, _ := obj.Get("counts").(ledger.Object)
		warn, _ := counts.Get("WARN").(float64)
		counts.Set("WARN", warn+float64(len(rows)))
		obj.Set("counts", counts)
		data, _ := ledger.Stringify(obj, false)
		fmt.Fprintln(out, string(data))
		return code
	}, 0, true
}
