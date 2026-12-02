package sudo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ErrSudoPermission indicates invalid sudo password or permission failure.
var ErrSudoPermission = errors.New("Invalid sudo password or user is not in sudoers")

// Context represents per-session in-RAM sudo elevation state (never persisted to disk).
type Context struct {
	Active     bool
	IsRoot     bool
	Mode       string // "none" | "root" | "nopasswd" | "password"
	Password   string
	ElevatedAt float64
}

// NeedsSudoPrefix returns true when commands should be wrapped with `sudo`.
func (c *Context) NeedsSudoPrefix() bool {
	return c != nil && c.Active && !c.IsRoot && (c.Mode == "nopasswd" || c.Mode == "password")
}

// Capability reports host sudo capability.
type Capability struct {
	Available bool
	IsRoot    bool
	Nopasswd  bool
	Binary    string
	User      string
}

// Status is the JSON payload returned by /api/auth/sudo/status and /api/auth/status.
type Status struct {
	Available  bool    `json:"available"`
	IsRoot     bool    `json:"is_root"`
	Nopasswd   bool    `json:"nopasswd"`
	User       string  `json:"user"`
	Active     bool    `json:"active"`
	Mode       string  `json:"mode"`
	ElevatedAt float64 `json:"elevated_at"`
}

// EnableResult is returned by POST /api/auth/sudo/enable.
type EnableResult struct {
	OK            bool   `json:"ok"`
	Active        bool   `json:"active"`
	IsRoot        bool   `json:"is_root"`
	Mode          string `json:"mode"`
	NeedsPassword bool   `json:"needs_password"`
	User          string `json:"user"`
}

// CmdResult holds captured output and exit code from RunPrivileged.
type CmdResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// CmdBytesResult holds raw byte output and exit code from RunPrivilegedBytes.
type CmdBytesResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

var (
	sessionsMu sync.RWMutex
	sessions   = map[string]*Context{}
)

func currentUsername() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		if idx := strings.LastIndex(u.Username, `\`); idx >= 0 {
			return u.Username[idx+1:]
		}
		return u.Username
	}
	if v := os.Getenv("USER"); v != "" {
		return v
	}
	if v := os.Getenv("USERNAME"); v != "" {
		return v
	}
	return "unknown"
}

// CheckCapability inspects whether sudo is installed and whether passwordless sudo works.
func CheckCapability() Capability {
	uname := currentUsername()
	if runtime.GOOS == "windows" {
		return Capability{Available: false, IsRoot: false, Nopasswd: false, User: uname}
	}
	if IsRunningAsRoot() {
		bin, _ := exec.LookPath("sudo")
		return Capability{Available: true, IsRoot: true, Nopasswd: true, Binary: bin, User: uname}
	}
	bin, err := exec.LookPath("sudo")
	if err != nil || bin == "" {
		return Capability{Available: false, IsRoot: false, Nopasswd: false, User: uname}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-n", "true")
	cmd.Stdin = nil
	nopasswd := cmd.Run() == nil

	return Capability{Available: true, IsRoot: false, Nopasswd: nopasswd, Binary: bin, User: uname}
}

// GetContext returns the active sudo context for sessionID (or root if running as root).
func GetContext(sessionID string) *Context {
	if IsRunningAsRoot() {
		return &Context{Active: true, IsRoot: true, Mode: "root"}
	}
	if sessionID == "" {
		return &Context{Mode: "none"}
	}
	sessionsMu.RLock()
	ctx, ok := sessions[sessionID]
	sessionsMu.RUnlock()
	if ok && ctx != nil && ctx.Active {
		// Return copy so callers can read safely
		cp := *ctx
		return &cp
	}
	return &Context{Mode: "none"}
}

// GetStatus returns the combined sudo capability and current session state.
func GetStatus(sessionID string) Status {
	cap := CheckCapability()
	ctx := GetContext(sessionID)
	mode := ctx.Mode
	if mode == "" {
		mode = "none"
	}
	return Status{
		Available:  cap.Available,
		IsRoot:     cap.IsRoot,
		Nopasswd:   cap.Nopasswd,
		User:       cap.User,
		Active:     ctx.Active,
		Mode:       mode,
		ElevatedAt: ctx.ElevatedAt,
	}
}

// EnableForSession activates sudo for the given session, validating password if needed.
func EnableForSession(sessionID string, password string) (EnableResult, error) {
	cap := CheckCapability()
	if !cap.Available {
		return EnableResult{}, errors.New("sudo is not available on this platform")
	}
	if cap.IsRoot {
		return EnableResult{OK: true, Active: true, IsRoot: true, Mode: "root", NeedsPassword: false, User: cap.User}, nil
	}
	now := float64(time.Now().UnixNano()) / 1e9
	if cap.Nopasswd {
		sessionsMu.Lock()
		sessions[sessionID] = &Context{Active: true, IsRoot: false, Mode: "nopasswd", ElevatedAt: now}
		sessionsMu.Unlock()
		return EnableResult{OK: true, Active: true, IsRoot: false, Mode: "nopasswd", NeedsPassword: false, User: cap.User}, nil
	}
	if password == "" {
		return EnableResult{OK: false, Active: false, IsRoot: false, Mode: "none", NeedsPassword: true, User: cap.User}, nil
	}

	sudoBin := cap.Binary
	if sudoBin == "" {
		sudoBin = "sudo"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, sudoBin, "-S", "-k", "-p", "", "-v")
	cmd.Stdin = strings.NewReader(password + "\n")
	if err := cmd.Run(); err != nil {
		return EnableResult{}, ErrSudoPermission
	}

	sessionsMu.Lock()
	sessions[sessionID] = &Context{Active: true, IsRoot: false, Mode: "password", Password: password, ElevatedAt: now}
	sessionsMu.Unlock()
	return EnableResult{OK: true, Active: true, IsRoot: false, Mode: "password", NeedsPassword: false, User: cap.User}, nil
}

// DisableForSession clears in-RAM sudo credentials for sessionID.
func DisableForSession(sessionID string) {
	if sessionID == "" {
		return
	}
	sessionsMu.Lock()
	if ctx, ok := sessions[sessionID]; ok {
		ctx.Password = ""
		ctx.Active = false
		delete(sessions, sessionID)
	}
	sessionsMu.Unlock()
}

// BuildPrivilegedCommand returns (finalArgv, passwordStdinPrefix).
func BuildPrivilegedCommand(argv []string, sudoCtx *Context, extraEnv map[string]string) ([]string, string) {
	if sudoCtx == nil || !sudoCtx.NeedsSudoPrefix() {
		return argv, ""
	}
	sudoBin, err := exec.LookPath("sudo")
	if err != nil || sudoBin == "" {
		sudoBin = "sudo"
	}
	var envPrefix []string
	if len(extraEnv) > 0 {
		envPrefix = append(envPrefix, "env")
		for k, v := range extraEnv {
			envPrefix = append(envPrefix, fmt.Sprintf("%s=%s", k, v))
		}
	}
	if sudoCtx.Mode == "nopasswd" {
		out := []string{sudoBin, "-n", "--"}
		out = append(out, envPrefix...)
		out = append(out, argv...)
		return out, ""
	}
	if sudoCtx.Mode == "password" && sudoCtx.Password != "" {
		out := []string{sudoBin, "-S", "-k", "-p", "", "--"}
		out = append(out, envPrefix...)
		out = append(out, argv...)
		return out, sudoCtx.Password + "\n"
	}
	return argv, ""
}

// RunPrivileged executes a command with optional sudo wrapping and timeout.
func RunPrivileged(argv []string, sudoCtx *Context, inputText string, extraEnv map[string]string, timeout time.Duration) CmdResult {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	finalCmd, pwPrefix := BuildPrivilegedCommand(argv, sudoCtx, extraEnv)
	if len(finalCmd) == 0 {
		return CmdResult{ExitCode: -1, Stderr: "empty command"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, finalCmd[0], finalCmd[1:]...)
	if len(extraEnv) > 0 {
		env := os.Environ()
		for k, v := range extraEnv {
			env = append(env, fmt.Sprintf("%s=%s", k, v))
		}
		cmd.Env = env
	}
	if pwPrefix != "" || inputText != "" {
		cmd.Stdin = strings.NewReader(pwPrefix + inputText)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
			if stderr.Len() == 0 {
				stderr.WriteString(err.Error())
			}
		}
	}
	return CmdResult{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: exitCode}
}

// RunPrivilegedBytes executes a command returning raw stdout/stderr bytes.
func RunPrivilegedBytes(argv []string, sudoCtx *Context, inputBytes []byte, timeout time.Duration) CmdBytesResult {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	finalCmd, pwPrefix := BuildPrivilegedCommand(argv, sudoCtx, nil)
	if len(finalCmd) == 0 {
		return CmdBytesResult{ExitCode: -1}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, finalCmd[0], finalCmd[1:]...)
	if pwPrefix != "" || len(inputBytes) > 0 {
		buf := append([]byte(pwPrefix), inputBytes...)
		cmd.Stdin = bytes.NewReader(buf)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
			if stderr.Len() == 0 {
				stderr.WriteString(err.Error())
			}
		}
	}
	return CmdBytesResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: exitCode}
}

// StartPrivilegedStream starts a long-running command with combined stdout/stderr pipe for streaming.
func StartPrivilegedStream(ctx context.Context, argv []string, sudoCtx *Context) (*exec.Cmd, io.ReadCloser, error) {
	finalCmd, pwPrefix := BuildPrivilegedCommand(argv, sudoCtx, nil)
	if len(finalCmd) == 0 {
		return nil, nil, errors.New("empty command")
	}
	cmd := exec.CommandContext(ctx, finalCmd[0], finalCmd[1:]...)
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	var stdinPipe io.WriteCloser
	var err error
	if pwPrefix != "" {
		stdinPipe, err = cmd.StdinPipe()
		if err != nil {
			_ = pr.Close()
			_ = pw.Close()
			return nil, nil, err
		}
	}

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, nil, err
	}

	if stdinPipe != nil {
		_, _ = io.WriteString(stdinPipe, pwPrefix)
		_ = stdinPipe.Close()
	}

	go func() {
		_ = cmd.Wait()
		_ = pw.Close()
	}()
	return cmd, pr, nil
}

// WritePrivilegedText writes UTF-8 text to path directly, falling back to `sudo tee` when sudo is active.
func WritePrivilegedText(targetPath, content string, sudoCtx *Context) error {
	parent := filepath.Dir(targetPath)
	if err := os.MkdirAll(parent, 0o755); err == nil {
		if err2 := os.WriteFile(targetPath, []byte(content), 0o644); err2 == nil {
			return nil
		} else if !os.IsPermission(err2) || sudoCtx == nil || !sudoCtx.NeedsSudoPrefix() {
			return err2
		}
	} else if !os.IsPermission(err) || sudoCtx == nil || !sudoCtx.NeedsSudoPrefix() {
		return err
	}

	mkRes := RunPrivileged([]string{"mkdir", "-p", parent}, sudoCtx, "", nil, 10*time.Second)
	if mkRes.ExitCode != 0 {
		msg := strings.TrimSpace(mkRes.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(mkRes.Stdout)
		}
		if msg == "" {
			msg = fmt.Sprintf("Failed to mkdir %s", parent)
		}
		return errors.New(msg)
	}

	teeRes := RunPrivileged([]string{"tee", targetPath}, sudoCtx, content, nil, 15*time.Second)
	if teeRes.ExitCode != 0 {
		msg := strings.TrimSpace(teeRes.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(teeRes.Stdout)
		}
		if msg == "" {
			msg = fmt.Sprintf("Failed to write %s", targetPath)
		}
		return errors.New(msg)
	}
	return nil
}

// UnlinkPrivileged deletes a file directly, falling back to `sudo rm -f` when sudo is active.
func UnlinkPrivileged(targetPath string, sudoCtx *Context) error {
	err := os.Remove(targetPath)
	if err == nil || os.IsNotExist(err) {
		return nil
	}
	if !os.IsPermission(err) || sudoCtx == nil || !sudoCtx.NeedsSudoPrefix() {
		return err
	}
	res := RunPrivileged([]string{"rm", "-f", targetPath}, sudoCtx, "", nil, 10*time.Second)
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		return errors.New(msg)
	}
	return nil
}
