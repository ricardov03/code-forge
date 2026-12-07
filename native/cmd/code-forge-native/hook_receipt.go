package main

// B1240: signed pre-commit receipts. `review --staged` writes one receipt per
// passed parent/index pair to <git common dir>/code-forge-hook/receipts/
// <hash(parent, tree)>. The text names the parent, the tree, every file the
// commit changes with its sha256 and how it passed (reviewed, cache, proven
// with the proving row's run and MAC, generated, config), then an HMAC-SHA256
// over that text. The key is the user's own hook signer,
// ~/.code-forge/store/hook-receipt.key (0600), never inside .git or the
// checkout, so a hand-made receipt cannot verify. The older plain `passed/`
// file stays as written before (B1077, B1235) but proves nothing: the
// `run start` audit reads only signed receipts. Any doubt (no key, a key
// other users can read, a bad MAC, another parent or tree) is no receipt.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gitx"
)

const hookReceiptHeader = "code-forge hook receipt v1"

// hookReceiptKeyPath is the user's hook signer; "" without an absolute HOME.
func hookReceiptKeyPath() string {
	home := os.Getenv("HOME")
	if home == "" || !filepath.IsAbs(home) {
		return ""
	}
	return filepath.Join(home, ".code-forge", "store", "hook-receipt.key")
}

// hookReceiptKey loads the signer; create makes it on first use. A key other
// users can read, or one that is not 32 bytes, is refused.
func hookReceiptKey(create bool) ([]byte, error) {
	path := hookReceiptKeyPath()
	if path == "" {
		return nil, errors.New("HOME is not an absolute path; no hook receipt signer")
	}
	info, err := os.Stat(path)
	if os.IsNotExist(err) && create {
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		key := make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		// Write a full temp file, then link it in place: a racing process
		// never reads a half-written key, and a failed write leaves none.
		tmp, e := os.CreateTemp(filepath.Dir(path), ".hook-receipt-key-")
		if e != nil {
			return nil, e
		}
		name := tmp.Name()
		defer os.Remove(name)
		_, err = tmp.Write(key)
		if closeErr := tmp.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, err
		}
		if e = os.Link(name, path); e == nil {
			return key, nil
		} else if !os.IsExist(e) {
			return nil, e
		}
		info, err = os.Stat(path) // another process made it first
	}
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("hook receipt signer " + path + " is accessible to other users; expected mode 600")
	}
	key, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("hook receipt signer " + path + " is not 32 bytes")
	}
	return key, nil
}

// hookReceiptPath is the signed receipt of the commit of parent with tree.
func hookReceiptPath(root, parent, tree string) (string, error) {
	dir, err := hookAuditDir(root)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "receipts", config.Hash([]string{parent, tree})), nil
}

func hookReceiptMAC(body string, key []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(body))
	return hex.EncodeToString(m.Sum(nil))
}

// hookReceiptVia is how a proven file passed: the proving row's run and MAC.
func hookReceiptVia(skips []stagedProofSkip) map[string]string {
	via := map[string]string{}
	for _, s := range skips {
		via[s.File] = "proven run=" + s.Run + " mac=" + s.MAC
	}
	return via
}

// hookReceiptWrite signs the receipt of the commit of parent with tree. via
// names how a file passed; any other changed file passed as fallback, except
// runtime config and state (.code-forge.yml, .code-forge/), which are never
// reviewed and are named "config".
func hookReceiptWrite(root, parent, tree string, via map[string]string, fallback string) error {
	key, err := hookReceiptKey(true)
	if err != nil {
		return err
	}
	out, err := gitx.Run(root, "diff", "--name-only", "-z", "--no-renames", parent, tree)
	if err != nil {
		return err
	}
	files := reviewSplitNul(out)
	entries := stagedFileEntries(root, tree, files)
	lines := []string{hookReceiptHeader, "parent " + parent, "tree " + tree}
	for _, file := range files {
		sum := "deleted"
		if data, ok := stagedTreeBlob(root, tree, file); ok {
			h := sha256.Sum256(data)
			sum = hex.EncodeToString(h[:])
		} else if e, ok := entries[file]; ok {
			sum = "mode:" + e.mode + ":" + e.oid // a symlink or submodule entry
		}
		how := via[file]
		if how == "" {
			how = fallback
			if file == config.Filename || file == ".code-forge" || strings.HasPrefix(file, ".code-forge/") {
				how = "config"
			}
		}
		lines = append(lines, "file "+strconv.Quote(file)+" sha256="+sum+" via="+how)
	}
	body := strings.Join(lines, "\n") + "\n"
	path, err := hookReceiptPath(root, parent, tree)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".receipt-")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.WriteString(body + "mac " + hookReceiptMAC(body, key) + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// hookReceiptValid is true only for a receipt of parent with tree whose MAC
// verifies with the user's hook signer. Fail closed.
func hookReceiptValid(root, parent, tree string) bool {
	path, err := hookReceiptPath(root, parent, tree)
	if err != nil {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	text := string(data)
	cut := strings.LastIndex(strings.TrimSuffix(text, "\n"), "\n")
	if cut < 0 || !strings.HasSuffix(text, "\n") {
		return false
	}
	body, last := text[:cut+1], strings.TrimSuffix(text[cut+1:], "\n")
	mac, ok := strings.CutPrefix(last, "mac ")
	if !ok {
		return false
	}
	key, err := hookReceiptKey(false)
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(mac)
	got, _ := hex.DecodeString(hookReceiptMAC(body, key))
	if err != nil || !hmac.Equal(want, got) {
		return false
	}
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	return len(lines) >= 3 && lines[0] == hookReceiptHeader && lines[1] == "parent "+parent && lines[2] == "tree "+tree
}
