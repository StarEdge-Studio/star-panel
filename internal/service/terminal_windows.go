//go:build windows

package service

import (
	"context"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/UserExistsError/conpty"
)

type winPTY struct {
	cpty    *conpty.ConPty
	decoder utf8StreamDecoder
	mu      sync.Mutex
	closed  bool
}

// StartPTYSession spawns a Windows ConPTY session.
func StartPTYSession(command []string, cwd string, cols, rows int) (PTYSession, error) {
	if len(command) == 0 {
		command = DefaultShellCommand()
	}
	if cols < 20 {
		cols = 100
	}
	if rows < 5 {
		rows = 30
	}
	quoted := make([]string, len(command))
	for i, arg := range command {
		if strings.ContainsAny(arg, " \t\"") {
			quoted[i] = `"` + strings.ReplaceAll(arg, `"`, `\"`) + `"`
		} else {
			quoted[i] = arg
		}
	}
	cmdLine := strings.Join(quoted, " ")
	cpty, err := conpty.Start(
		cmdLine,
		conpty.ConPtyDimensions(cols, rows),
		conpty.ConPtyWorkDir(resolvePTYCwd(cwd)),
		conpty.ConPtyEnv(EnsureUTF8Env(os.Environ())),
	)
	if err != nil {
		return nil, err
	}
	return &winPTY{cpty: cpty}, nil
}

func (w *winPTY) ReadChunk() (string, error) {
	buf := make([]byte, 4096)
	n, err := w.cpty.Read(buf)
	if n > 0 {
		return w.decoder.Decode(buf[:n]), nil
	}
	if err == nil {
		return "", io.EOF
	}
	return "", err
}

func (w *winPTY) Write(data string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return io.ErrClosedPipe
	}
	_, err := w.cpty.Write([]byte(data))
	return err
}

func (w *winPTY) Resize(cols, rows int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	if cols < 20 {
		cols = 20
	} else if cols > 500 {
		cols = 500
	}
	if rows < 5 {
		rows = 5
	} else if rows > 200 {
		rows = 200
	}
	return w.cpty.Resize(cols, rows)
}

func (w *winPTY) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	w.mu.Unlock()
	_ = w.cpty.Close()
	_, _ = w.cpty.Wait(context.Background())
	return nil
}
