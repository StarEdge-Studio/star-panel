//go:build !windows

package service

import (
	"io"
	"os"
	"os/exec"
	"sync"

	"github.com/creack/pty"
)

type posixPTY struct {
	cmd     *exec.Cmd
	ptmx    *os.File
	decoder utf8StreamDecoder
	mu      sync.Mutex
	closed  bool
}

// StartPTYSession spawns an interactive POSIX PTY with UTF-8 locale guaranteed.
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
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = resolvePTYCwd(cwd)
	cmd.Env = EnsureUTF8Env(os.Environ())

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
	if err != nil {
		return nil, err
	}
	return &posixPTY{cmd: cmd, ptmx: ptmx}, nil
}

func (p *posixPTY) ReadChunk() (string, error) {
	buf := make([]byte, 4096)
	n, err := p.ptmx.Read(buf)
	if n > 0 {
		return p.decoder.Decode(buf[:n]), nil
	}
	if err == nil {
		return "", io.EOF
	}
	return "", err
}

func (p *posixPTY) Write(data string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return io.ErrClosedPipe
	}
	_, err := p.ptmx.Write([]byte(data))
	return err
}

func (p *posixPTY) Resize(cols, rows int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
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
	return pty.Setsize(p.ptmx, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
}

func (p *posixPTY) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()

	_ = p.ptmx.Close()
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		_, _ = p.cmd.Process.Wait()
	}
	return nil
}
