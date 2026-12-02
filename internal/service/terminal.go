package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf8"
)

// PTYSession abstracts an interactive terminal session across POSIX and Windows.
type PTYSession interface {
	ReadChunk() (string, error)
	Write(data string) error
	Resize(cols, rows int) error
	Close() error
}

// DefaultShellCommand selects the user's interactive login shell.
func DefaultShellCommand() []string {
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("pwsh"); err == nil {
			return []string{p, "-NoLogo"}
		}
		if p, err := exec.LookPath("powershell"); err == nil {
			return []string{p, "-NoLogo"}
		}
		return []string{"cmd.exe"}
	}
	candidates := []string{os.Getenv("SHELL"), "/bin/bash", "/bin/zsh", "/bin/sh"}
	for _, sh := range candidates {
		if sh == "" {
			continue
		}
		if _, err := os.Stat(sh); err == nil {
			if strings.HasSuffix(sh, "bash") || strings.HasSuffix(sh, "zsh") {
				return []string{sh, "-l"}
			}
			return []string{sh}
		}
	}
	return []string{"/bin/sh"}
}

var (
	utf8LocaleOnce sync.Once
	utf8LocaleVal  string
)

// DetectUTF8Locale picks an installed UTF-8 locale on POSIX so oh-my-zsh / powerlevel10k render cleanly.
func DetectUTF8Locale() string {
	utf8LocaleOnce.Do(func() {
		utf8LocaleVal = "C.UTF-8"
		if runtime.GOOS == "windows" {
			utf8LocaleVal = "en_US.UTF-8"
			return
		}
		out, err := exec.Command("locale", "-a").Output()
		if err != nil {
			return
		}
		lines := strings.Split(string(out), "\n")
		lowerMap := map[string]string{}
		avail := make([]string, 0, len(lines))
		for _, ln := range lines {
			s := strings.TrimSpace(ln)
			if s != "" {
				lowerMap[strings.ToLower(s)] = s
				avail = append(avail, s)
			}
		}
		for _, pref := range []string{"en_us.utf-8", "en_us.utf8", "c.utf-8", "c.utf8", "zh_cn.utf-8", "zh_cn.utf8"} {
			if v, ok := lowerMap[pref]; ok {
				utf8LocaleVal = v
				return
			}
		}
		for _, loc := range avail {
			low := strings.ToLower(loc)
			if strings.Contains(low, "utf-8") || strings.Contains(low, "utf8") {
				utf8LocaleVal = loc
				return
			}
		}
	})
	return utf8LocaleVal
}

// EnsureUTF8Env sets TERM, COLORTERM, and guarantees a UTF-8 locale on POSIX.
func EnsureUTF8Env(envList []string) []string {
	m := map[string]string{}
	order := make([]string, 0, len(envList)+4)
	for _, kv := range envList {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if _, exists := m[k]; !exists {
			order = append(order, k)
		}
		m[k] = v
	}
	set := func(k, v string) {
		if _, exists := m[k]; !exists {
			order = append(order, k)
		}
		m[k] = v
	}
	set("TERM", "xterm-256color")
	set("COLORTERM", "truecolor")
	if runtime.GOOS != "windows" {
		hasUTF8 := false
		for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
			if strings.Contains(strings.ToLower(m[k]), "utf") {
				hasUTF8 = true
				break
			}
		}
		if !hasUTF8 {
			set("LANG", DetectUTF8Locale())
			if up := strings.ToUpper(m["LC_ALL"]); up == "C" || up == "POSIX" {
				delete(m, "LC_ALL")
			}
			if up := strings.ToUpper(m["LC_CTYPE"]); up == "C" || up == "POSIX" {
				delete(m, "LC_CTYPE")
			}
		}
	}
	out := make([]string, 0, len(m))
	for _, k := range order {
		if v, ok := m[k]; ok {
			out = append(out, k+"="+v)
		}
	}
	return out
}

func resolvePTYCwd(cwd string) string {
	if cwd != "" {
		if fi, err := os.Stat(cwd); err == nil && fi.IsDir() {
			return cwd
		}
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return filepath.Clean(".")
}

// utf8StreamDecoder prevents multi-byte UTF-8 Powerline/Nerd Font glyphs from being corrupted across read chunks.
type utf8StreamDecoder struct {
	pending []byte
}

func (d *utf8StreamDecoder) Decode(chunk []byte) string {
	if len(chunk) == 0 {
		return ""
	}
	buf := chunk
	if len(d.pending) > 0 {
		buf = append(d.pending, chunk...)
		d.pending = nil
	}
	// Check up to the last 3 bytes for an incomplete trailing UTF-8 sequence
	tail := 0
	maxCheck := 3
	if len(buf) < maxCheck {
		maxCheck = len(buf)
	}
	for i := 1; i <= maxCheck; i++ {
		b := buf[len(buf)-i]
		// Leading byte of a multi-byte UTF-8 sequence (11xxxxxx)
		if b&0xC0 == 0xC0 {
			if !utf8.FullRune(buf[len(buf)-i:]) {
				tail = i
			}
			break
		}
		// ASCII byte means everything before/at it is complete
		if b&0x80 == 0 {
			break
		}
	}
	if tail > 0 {
		d.pending = append([]byte(nil), buf[len(buf)-tail:]...)
		buf = buf[:len(buf)-tail]
	}
	return strings.ToValidUTF8(string(buf), "\uFFFD")
}
