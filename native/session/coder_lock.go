package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ricardov03/code-forge/native/testslot"
)

// coderPlace is one coder's place in the machine-wide count of live coders
// (B1399): a shared flock on <queue folder>/coder.lock for the whole session.
// The model CLI inherits the open file, so the kernel frees the place when the
// last of the two processes ends or crashes. That is why close only closes: an
// explicit unlock would free the place for a CLI that still runs. The lock file
// is persistent and never removed, else two coders could lock different files.
type coderPlace struct {
	file  *os.File // nil: no place is held
	other string   // the last answer to "is another coder running": yes, no or unknown
}

type coderPlaceKey struct{}

// takeAlone takes the place only when no other coder holds one. The exclusive
// lock proves that; it is then converted to the shared lock that a live coder
// holds. flock may drop the exclusive lock before the shared one is there, and
// in that gap a second coder could pass too. So the try and the conversion run
// under the gate: of two coders that try together at most one gets the place.
func (p *coderPlace) takeAlone() bool {
	gate, err := lockCoderFileSoon("coder.gate", syscall.LOCK_EX)
	if err != nil { // also when it is busy: that does not prove a running coder
		p.other = fmt.Sprintf("unknown (coder.gate: %v)", err)
		return false
	}
	defer gate.Close()
	f, err := lockCoderFile("coder.lock", syscall.LOCK_EX)
	if err == nil {
		if err = flockNow(f, syscall.LOCK_SH); err == nil {
			p.file, p.other = f, "no"
			return true
		}
		_ = f.Close()
	}
	p.answer(err)
	return false
}

// look only answers whether another coder holds a place.
func (p *coderPlace) look() {
	f, err := lockCoderFile("coder.lock", syscall.LOCK_EX)
	if err == nil {
		_ = f.Close()
	}
	p.answer(err)
}

func (p *coderPlace) answer(err error) {
	switch {
	case err == nil:
		p.other = "no"
	case errors.Is(err, syscall.EWOULDBLOCK):
		p.other = "yes"
	default:
		p.other = fmt.Sprintf("unknown (%v)", err)
	}
}

// share takes the place of a coder that starts without pressure, beside any
// others. It needs no gate: it claims nothing about other coders.
func (p *coderPlace) share() error {
	f, err := lockCoderFileSoon("coder.lock", syscall.LOCK_SH)
	if err == nil {
		p.file = f
	}
	return err
}

// files is what the model CLI inherits (exec.Cmd.ExtraFiles).
func (p *coderPlace) files() []*os.File {
	if p == nil || p.file == nil {
		return nil
	}
	return []*os.File{p.file}
}

func (p *coderPlace) close() {
	if p.file != nil {
		_ = p.file.Close()
		p.file = nil
	}
}

// lockCoderFileSoon retries briefly, for a lock that others hold only for a moment.
func lockCoderFileSoon(name string, how int) (*os.File, error) {
	for try := 1; ; try++ {
		f, err := lockCoderFile(name, how)
		if !errors.Is(err, syscall.EWOULDBLOCK) || try == 5 {
			return f, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// lockCoderFile opens a persistent file in the queue folder and locks it without
// waiting. A symlink, a folder or any other non-regular file there is an error.
func lockCoderFile(name string, how int) (*os.File, error) {
	q, err := testslot.Default()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(q.Dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(q.Dir, name), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = errors.New(name + " is not a regular file")
	}
	if err == nil {
		err = flockNow(f, how)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func flockNow(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB); err != syscall.EINTR {
			return err
		}
	}
}
