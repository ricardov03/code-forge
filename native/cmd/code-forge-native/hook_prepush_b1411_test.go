package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// B1411: a push by URL does not move the local origin/main, so the push gate
// asks the remote it pushes to for its default branch. The remotes are local
// bare repositories; a fake ssh serves them and logs each service name.

const (
	b1411Login  = "login-b1411"
	b1411Stderr = "stderr-secret-b1411"
)

type b1411Fix struct {
	b1235Fix
	remote, url     string
	log, mode, pids string // of the fake ssh
}

// b1411Setup is the real case: origin/main is stale, and the remote main
// holds two unreviewed commits that landed by URL. The hook is installed.
func b1411Setup(t *testing.T) *b1411Fix {
	t.Helper()
	base, remote := b1237Setup(t)
	f := &b1411Fix{b1235Fix: base, remote: remote, log: filepath.Join(base.dir, "ssh-log"), mode: filepath.Join(base.dir, "ssh-mode"), pids: filepath.Join(base.dir, "ssh-pids")}
	f.url = f.sshURL(remote)
	f.mustGit(t, f.dir, "--git-dir", remote, "symbolic-ref", "HEAD", "refs/heads/main")
	ssh := filepath.Join(f.bin, "fake-ssh")
	b460Write(t, ssh, `#!/bin/sh
service=${2%% *}
echo "$service" >> '`+f.log+`'
if [ "$service" = git-upload-pack ]; then
	case "$(cat '`+f.mode+`' 2>/dev/null)" in
	hang) sleep 90 & echo "$! $$" >> '`+f.pids+`'; wait; exit 1 ;;
	refuse) echo "fatal: `+b1411Stderr+`" >&2; exit 1 ;;
	esac
fi
exec sh -c "$2"
`)
	if err := os.Chmod(ssh, 0755); err != nil {
		t.Fatal(err)
	}
	f.env = append(f.env, "GIT_SSH_COMMAND="+ssh, "GIT_SSH_VARIANT=simple")
	stale := f.mustGit(t, f.repo, "rev-parse", "origin/main")
	f.commitNoHook(t, "src/landed1.txt", "LANDED-ONE\n")
	tip := f.commitNoHook(t, "src/landed2.txt", "LANDED-TWO\n")
	f.mustGit(t, f.repo, "push", "-q", f.url, "main:main")
	if got := f.remoteMain(t, remote); got != tip {
		t.Fatalf("remote main = %s, want the landed tip %s", got, tip)
	}
	if got := f.mustGit(t, f.repo, "rev-parse", "origin/main"); got != stale {
		t.Fatalf("origin/main moved to %s: the fixture is not the stale case", got)
	}
	f.cf(t, "hook", "install", "--pre-push", "--max", "30")
	return f
}

func (f *b1411Fix) sshURL(path string) string {
	return "ssh://" + b1411Login + "@b1411.invalid" + path
}

// branch commits file on a new branch cut from start.
func (f *b1411Fix) branch(t *testing.T, name, start, file, content string) string {
	t.Helper()
	f.mustGit(t, f.repo, "switch", "-qc", name, start)
	return f.commitNoHook(t, file, content)
}

// push pushes refs to url and returns the text, the packets of the new
// reviewer calls and how often the remote was asked for its refs.
func (f *b1411Fix) push(t *testing.T, url string, refs ...string) (string, []string, int) {
	t.Helper()
	before := len(f.callPackets(t))
	b460Write(t, f.log, "")
	code, text := f.git(t, f.repo, append([]string{"push", url}, refs...)...)
	if code != 0 {
		t.Fatalf("push %v = %d\n%s", refs, code, text)
	}
	log, err := os.ReadFile(f.log)
	if err != nil {
		t.Fatal(err)
	}
	return text, f.callPackets(t)[before:], strings.Count(string(log), "git-upload-pack")
}

// direct calls `hook pre-push origin <url>` as git does for sha on a new branch.
func (f *b1411Fix) direct(t *testing.T, env []string, sha, url string) string {
	t.Helper()
	line := "refs/heads/feature " + sha + " refs/heads/feature " + strings.Repeat("0", 40)
	code, out, errText := b969Exec(t, f.repo, append(append([]string{}, f.env...), env...),
		"sh", "-c", `printf '%s\n' "$1" | "$2" hook pre-push --max 30 origin "$3"`, "sh", line, f.binary, url)
	if code != 0 {
		t.Fatalf("hook pre-push = %d\n%s%s", code, out, errText)
	}
	return out + errText
}

func (f *b1411Fix) remoteRef(t *testing.T, ref string) string {
	t.Helper()
	return f.mustGit(t, f.dir, "--git-dir", f.remote, "rev-parse", ref)
}

// otherClone pushes one commit of another clone to branch of the remote, so
// that its sha is not known in f.repo.
func (f *b1411Fix) otherClone(t *testing.T, branch string) {
	t.Helper()
	other := filepath.Join(f.dir, "other")
	f.mustGit(t, f.dir, "clone", "-q", f.remote, other)
	f.mustGit(t, other, "switch", "-q", branch)
	f.mustGit(t, other, "commit", "-q", "--allow-empty", "-m", "from another clone")
	f.mustGit(t, other, "push", "-q", "origin", branch)
	sha := f.mustGit(t, other, "rev-parse", "HEAD")
	if code, _ := f.git(t, f.repo, "cat-file", "-e", sha); code == 0 {
		t.Fatalf("%s is known locally: the fixture is wrong", sha)
	}
}

func b1411WantChecked(t *testing.T, text string, checked, reviewed int) {
	t.Helper()
	if want := fmt.Sprintf("hook pre-push: %d commit(s) checked, %d reviewed", checked, reviewed); !strings.Contains(text, want) {
		t.Fatalf("output does not say %q:\n%s", want, text)
	}
}

// b1411WantCalls asserts exactly one reviewer call for each marker, in order.
func b1411WantCalls(t *testing.T, calls []string, want ...string) {
	t.Helper()
	if len(calls) != len(want) {
		t.Fatalf("reviewer calls = %d, want %d (%v):\n%s", len(calls), len(want), want, strings.Join(calls, "\n"))
	}
	for i, marker := range want {
		if !strings.Contains(calls[i], marker) {
			t.Fatalf("reviewer call %d does not hold %s:\n%s", i+1, marker, calls[i])
		}
	}
}

func TestB1411StaleTrackingRefReviewsOnlyNewCommit(t *testing.T) {
	f := b1411Setup(t)
	sha := f.branch(t, "feature", "main", "src/new.txt", "NEW-WORK\n")
	text, calls, asked := f.push(t, f.url, "feature")
	b1411WantCalls(t, calls, "NEW-WORK")
	b1411WantChecked(t, text, 1, 1)
	if strings.Contains(calls[0], "LANDED-") {
		t.Fatalf("the reviewer got a landed file:\n%s", calls[0])
	}
	if got := f.remoteRef(t, "feature"); got != sha {
		t.Fatalf("remote feature = %s, want %s", got, sha)
	}
	if asked != 1 {
		t.Fatalf("remote asked %d times, want 1", asked)
	}

	// Two new branches in one push: one question for both.
	f.branch(t, "two", "main", "src/two.txt", "BRANCH-TWO\n")
	f.branch(t, "three", "main", "src/three.txt", "BRANCH-THREE\n")
	text, calls, asked = f.push(t, f.url, "two", "three")
	if len(calls) != 2 || strings.Contains(strings.Join(calls, ""), "LANDED-") {
		t.Fatalf("reviewer calls = %d, want the 2 new commits:\n%s", len(calls), strings.Join(calls, "\n"))
	}
	b1411WantChecked(t, text, 2, 2)
	if asked != 1 {
		t.Fatalf("remote asked %d times for two new branches, want 1", asked)
	}

	// Nothing outgoing even with the wide base: no question.
	text, _, asked = f.push(t, f.url, "origin/main:refs/heads/empty")
	b1411WantChecked(t, text, 0, 0)
	if asked != 0 {
		t.Fatalf("remote asked %d times for an empty list, want 0", asked)
	}

	// A remote sha that is known locally is the base itself: no question.
	f.commitNoHook(t, "src/three.txt", "BRANCH-THREE-MORE\n")
	text, calls, asked = f.push(t, f.url, "three")
	b1411WantCalls(t, calls, "BRANCH-THREE-MORE")
	b1411WantChecked(t, text, 1, 1)
	if asked != 0 {
		t.Fatalf("remote asked %d times for a known remote sha, want 0", asked)
	}

	// A remote sha that is not known locally takes the same narrow base: the
	// two commits of branch two, the first with its receipt.
	f.otherClone(t, "two")
	f.mustGit(t, f.repo, "switch", "-q", "two")
	sha = f.commitNoHook(t, "src/two-more.txt", "TWO-MORE\n")
	text, calls, asked = f.push(t, f.url, "+two:two")
	b1411WantCalls(t, calls, "TWO-MORE")
	b1411WantChecked(t, text, 2, 1)
	if got := f.remoteRef(t, "two"); got != sha || asked != 1 {
		t.Fatalf("remote two = %s (want %s), asked %d times (want 1)", got, sha, asked)
	}
}

func TestB1411LookupFailureKeepsWideReview(t *testing.T) {
	wide := []string{"LANDED-ONE", "LANDED-TWO", "NEW-WORK"}
	quiet := func(t *testing.T, text string) {
		t.Helper()
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(line, "hook pre-push:") && (strings.Contains(line, b1411Login) || strings.Contains(line, "://")) {
				t.Fatalf("the hook printed the URL: %s", line)
			}
		}
		if strings.Contains(text, b1411Stderr) {
			t.Fatalf("the hook printed the error text of the lookup:\n%s", text)
		}
	}
	for _, row := range []struct {
		name  string
		setup func(t *testing.T, f *b1411Fix) string // returns the push URL
		want  []string
	}{
		{"control: the lookup works", func(t *testing.T, f *b1411Fix) string { return f.url }, wide[2:]},
		{"the lookup hangs", func(t *testing.T, f *b1411Fix) string {
			b460Write(t, f.mode, "hang\n")
			return f.url
		}, wide},
		{"the lookup is refused", func(t *testing.T, f *b1411Fix) string {
			b460Write(t, f.mode, "refuse\n")
			return f.url
		}, wide},
		{"an empty remote", func(t *testing.T, f *b1411Fix) string {
			f.remote = filepath.Join(f.dir, "empty.git")
			f.mustGit(t, f.dir, "init", "--bare", "-q", f.remote)
			return f.sshURL(f.remote)
		}, wide},
		{"a HEAD sha that is not known locally", func(t *testing.T, f *b1411Fix) string {
			f.otherClone(t, "main")
			return f.url
		}, wide},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := b1411Setup(t)
			sha := f.branch(t, "feature", "main", "src/new.txt", "NEW-WORK\n")
			url := row.setup(t, f)
			start := time.Now()
			text, calls, asked := f.push(t, url, "feature")
			elapsed := time.Since(start)
			b1411WantCalls(t, calls, row.want...)
			b1411WantChecked(t, text, len(row.want), len(row.want))
			quiet(t, text)
			if asked != 1 {
				t.Fatalf("remote asked %d times, want 1", asked)
			}
			if got := f.remoteRef(t, "feature"); got != sha {
				t.Fatalf("remote feature = %s, want %s", got, sha)
			}
			if row.name != "the lookup hangs" {
				return
			}
			t.Logf("push with a hanging lookup: %s", elapsed)
			if elapsed > 60*time.Second {
				t.Fatalf("push took %s: it waited for the 90 second sleep", elapsed)
			}
			data, err := os.ReadFile(f.pids)
			pids := strings.Fields(string(data))
			if err != nil || len(pids) != 2 {
				t.Fatalf("pids of the hanging lookup = %q, %v; want 2", data, err)
			}
			for _, field := range pids {
				pid, err := strconv.Atoi(field)
				if err != nil {
					t.Fatal(err)
				}
				alive := true
				for i := 0; i < 40 && alive; i++ {
					if alive = syscall.Kill(pid, 0) == nil; alive {
						time.Sleep(50 * time.Millisecond)
					}
				}
				if alive {
					_ = syscall.Kill(pid, syscall.SIGKILL)
					t.Errorf("process %d of the lookup is still alive", pid)
				}
			}
		})
	}

	t.Run("a URL that begins with a dash is no option", func(t *testing.T) {
		f := b1411Setup(t)
		sha := f.branch(t, "feature", "main", "src/new.txt", "NEW-WORK\n")
		// Read as an option, -q leaves HEAD as the repository to ask, and
		// this link would then answer with the landed tip.
		if err := os.Symlink(f.remote, filepath.Join(f.repo, "HEAD")); err != nil {
			t.Fatal(err)
		}
		text := f.direct(t, nil, sha, "-q")
		b1411WantCalls(t, f.callPackets(t), wide...)
		b1411WantChecked(t, text, 3, 3)
	})

	t.Run("no askpass, but the user's credential helper", func(t *testing.T) {
		f := b1411Setup(t)
		sha := f.branch(t, "feature", "main", "src/new.txt", "NEW-WORK\n")
		f.mustGit(t, f.dir, "--git-dir", f.remote, "update-server-info")
		var hits atomic.Int32
		files := http.FileServer(http.Dir(f.remote))
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			if user, pass, _ := r.BasicAuth(); user != b1411Login || pass != "right" {
				w.Header().Set("WWW-Authenticate", `Basic realm="b1411"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			files.ServeHTTP(w, r)
		}))
		defer server.Close()
		url := strings.Replace(server.URL, "://", "://"+b1411Login+"@", 1)
		marker, askpass := filepath.Join(f.dir, "askpass-ran"), filepath.Join(f.bin, "askpass")
		b460Write(t, askpass, "#!/bin/sh\necho ran >> '"+marker+"'\necho wrong\n")
		if err := os.Chmod(askpass, 0755); err != nil {
			t.Fatal(err)
		}
		env := []string{"GIT_ASKPASS=" + askpass, "SSH_ASKPASS=" + askpass, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.askPass", "GIT_CONFIG_VALUE_0=" + askpass}
		text := f.direct(t, env, sha, url)
		if hits.Load() == 0 {
			t.Fatal("the remote was not asked")
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("the lookup ran an askpass program: %v", err)
		}
		b1411WantCalls(t, f.callPackets(t), wide...)
		b1411WantChecked(t, text, 3, 3)
		quiet(t, text)
		// Control: plain git with this environment does run the askpass.
		if code, _, _ := b969Exec(t, f.repo, append(append([]string{}, f.env...), env...), "git", "ls-remote", "--", url, "HEAD"); code == 0 {
			t.Fatal("control: git read the remote with a wrong password")
		}
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("control: git never asked for a password: %v", err)
		}
		// A helper that git hands down in the environment still works.
		helper := []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0=!echo password=right; :"}
		b1411WantChecked(t, f.direct(t, helper, sha, url), 1, 0)
	})

	t.Run("an answer that is not one plain HEAD line", func(t *testing.T) {
		f := b1411Setup(t)
		sha := f.branch(t, "feature", "main", "src/new.txt", "NEW-WORK\n")
		tip := f.remoteMain(t, f.remote)
		answer := filepath.Join(f.dir, "answer")
		// The hook is called without git here, so this git is first on PATH.
		b460Write(t, filepath.Join(f.bin, "git"), "#!/bin/sh\n[ \"$1\" = ls-remote ] && exec cat '"+answer+"'\nexec /usr/bin/git \"$@\"\n")
		if err := os.Chmod(filepath.Join(f.bin, "git"), 0755); err != nil {
			t.Fatal(err)
		}
		for _, row := range []struct {
			name, answer string
			checked      int
		}{
			{"control: HEAD next to a ref that only ends in /HEAD", sha + "\trefs/remotes/x/HEAD\n" + tip + "\tHEAD\n", 1},
			{"only a ref that ends in /HEAD", tip + "\trefs/remotes/x/HEAD\n", 3},
			{"two HEAD lines", tip + "\tHEAD\n" + sha + "\tHEAD\n", 3},
			{"a branch name in place of a sha", "main\tHEAD\n", 3},
			{"an option in place of a sha", "--all\tHEAD\n", 3},
			{"a short sha", tip[:12] + "\tHEAD\n", 3},
			{"a SHA-256 length sha", tip + strings.Repeat("0", 24) + "\tHEAD\n", 3},
			{"a sha of no valid length", tip + "00\tHEAD\n", 3},
			{"no answer", "", 3},
		} {
			b460Write(t, answer, row.answer)
			text := f.direct(t, nil, sha, f.url)
			if want := fmt.Sprintf(" %d commit(s) checked", row.checked); !strings.Contains(text, want) {
				t.Errorf("%s: output does not say %q:\n%s", row.name, want, text)
			}
		}
	})
}

func TestB1411OtherRemoteBranchIsStillReviewed(t *testing.T) {
	f := b1411Setup(t)
	sha := f.branch(t, "other", "main", "src/other.txt", "OTHER-BRANCH\n")
	f.mustGit(t, f.repo, "push", "--no-verify", "-q", f.url, "other")
	if got := f.remoteRef(t, "other"); got != sha {
		t.Fatalf("remote other = %s, want %s", got, sha)
	}
	text, calls, _ := f.push(t, f.url, "other:refs/heads/feature")
	b1411WantCalls(t, calls, "OTHER-BRANCH")
	b1411WantChecked(t, text, 1, 1)
	if strings.Contains(calls[0], "LANDED-") {
		t.Fatalf("the reviewer got a file of the remote main:\n%s", calls[0])
	}
	if got := f.remoteRef(t, "feature"); got != sha {
		t.Fatalf("remote feature = %s, want %s", got, sha)
	}
}
