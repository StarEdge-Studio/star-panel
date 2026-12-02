package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

func (s *Server) registerTerminalRoutes() {
	s.mux.HandleFunc("GET /api/terminal/snippets", s.requireAuth(s.handleListSnippets))
	s.mux.HandleFunc("POST /api/terminal/snippets", s.requireAuth(s.handleCreateSnippet))
	s.mux.HandleFunc("DELETE /api/terminal/snippets/{snippet_id}", s.requireAuth(s.handleDeleteSnippet))
	s.mux.HandleFunc("GET /api/terminal/ws", s.handleWSTerminal)
}

func (s *Server) handleListSnippets(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	out := make([]map[string]any, 0)
	rows, err := s.DB.SQL().Query("SELECT id, name, command, category, description, created_at FROM terminal_snippets ORDER BY category ASC, id ASC")
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			var name, cmd, cat, desc string
			var createdAt float64
			if rows.Scan(&id, &name, &cmd, &cat, &desc, &createdAt) == nil {
				out = append(out, map[string]any{
					"id": id, "name": name, "command": cmd, "category": cat, "description": desc, "created_at": createdAt,
				})
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"snippets": out})
}

func (s *Server) handleCreateSnippet(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Name        string `json:"name"`
		Command     string `json:"command"`
		Category    string `json:"category"`
		Description string `json:"description"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	cat := strings.TrimSpace(body.Category)
	if cat == "" {
		cat = "General"
	}
	res, err := s.DB.SQL().Exec(
		"INSERT INTO terminal_snippets (name, command, category, description, created_at) VALUES (?, ?, ?, ?, ?)",
		strings.TrimSpace(body.Name), body.Command, cat, strings.TrimSpace(body.Description), float64(time.Now().UnixNano())/1e9,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

func (s *Server) handleDeleteSnippet(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	id, err := strconv.ParseInt(r.PathValue("snippet_id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid snippet id")
		return
	}
	_, _ = s.DB.SQL().Exec("DELETE FROM terminal_snippets WHERE id = ?", id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWSTerminal(w http.ResponseWriter, r *http.Request) {
	conn, user, ok := s.upgradeAuthedWS(w, r)
	if !ok {
		return
	}
	defer conn.Close()
	ws := &safeWS{conn: conn}

	q := r.URL.Query()
	cwd := q.Get("cwd")
	rtName := q.Get("runtime")
	containerID := q.Get("container")
	shell := q.Get("shell")
	if shell == "" {
		shell = "/bin/sh"
	}
	wantSudo := queryBool(r, "sudo", false)
	cols := queryInt(r, "cols", 100, 20, 500)
	rows := queryInt(r, "rows", 30, 5, 200)

	sudoCtx := sudo.GetContext(user.SessionID)
	var command []string
	initialStdin := ""
	resourceLabel := cwd
	if resourceLabel == "" {
		resourceLabel = "host-shell"
	}

	if rtName != "" && containerID != "" {
		binary := "docker"
		if strings.HasPrefix(strings.ToLower(rtName), "podman") {
			binary = "podman"
		}
		resolvedBin, err := exec.LookPath(binary)
		if err != nil || resolvedBin == "" {
			_ = ws.WriteJSON(map[string]any{"type": "output", "data": fmt.Sprintf("\r\n\x1b[31mError: '%s' CLI not found on host.\x1b[0m\r\n", binary)})
			return
		}
		var execCmd []string
		if shell == "auto" {
			execCmd = []string{resolvedBin, "exec", "-it", containerID, "/bin/sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh"}
		} else {
			execCmd = []string{resolvedBin, "exec", "-it", containerID, shell}
		}
		if wantSudo && sudoCtx.NeedsSudoPrefix() {
			sudoBin, _ := exec.LookPath("sudo")
			if sudoBin == "" {
				sudoBin = "sudo"
			}
			if sudoCtx.Mode == "nopasswd" {
				command = append([]string{sudoBin, "-n", "--"}, execCmd...)
			} else if sudoCtx.Mode == "password" && sudoCtx.Password != "" {
				command = append([]string{sudoBin, "-S", "-k", "-p", "", "--"}, execCmd...)
				initialStdin = sudoCtx.Password + "\n"
			} else {
				command = execCmd
			}
		} else {
			command = execCmd
		}
		resourceLabel = rtName + ":" + containerID
	} else if wantSudo && sudoCtx.NeedsSudoPrefix() {
		sudoBin, _ := exec.LookPath("sudo")
		if sudoBin == "" {
			sudoBin = "sudo"
		}
		flag := "-i"
		if cwd != "" {
			flag = "-s"
		}
		if sudoCtx.Mode == "nopasswd" {
			command = []string{sudoBin, "-n", flag}
		} else if sudoCtx.Mode == "password" && sudoCtx.Password != "" {
			command = []string{sudoBin, "-S", "-k", "-p", "", flag}
			initialStdin = sudoCtx.Password + "\n"
		}
		if cwd != "" {
			resourceLabel = "sudo-shell:" + cwd
		} else {
			resourceLabel = "sudo-shell:root"
		}
	}

	session, err := service.StartPTYSession(command, cwd, cols, rows)
	if err != nil {
		_ = ws.WriteJSON(map[string]any{"type": "output", "data": fmt.Sprintf("\r\n\x1b[31mFailed to start terminal session: %s\x1b[0m\r\n", err.Error())})
		return
	}
	defer session.Close()

	if initialStdin != "" {
		time.Sleep(120 * time.Millisecond)
		_ = session.Write(initialStdin)
	}

	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "terminal.open", resourceLabel, "", "ok")

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			chunk, err := session.ReadChunk()
			if chunk != "" {
				if werr := ws.WriteJSON(map[string]any{"type": "output", "data": chunk}); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	for {
		_, rawMsg, err := conn.ReadMessage()
		if err != nil {
			break
		}
		var msg struct {
			Type string `json:"type"`
			Data string `json:"data"`
			Cols int    `json:"cols"`
			Rows int    `json:"rows"`
		}
		if jerr := json.Unmarshal(rawMsg, &msg); jerr != nil {
			_ = session.Write(string(rawMsg))
			continue
		}
		switch msg.Type {
		case "input":
			if msg.Data != "" {
				_ = session.Write(msg.Data)
			}
		case "resize":
			if msg.Cols > 0 && msg.Rows > 0 {
				_ = session.Resize(msg.Cols, msg.Rows)
			}
		case "ping":
			_ = ws.WriteJSON(map[string]any{"type": "pong"})
		}
	}
	_ = session.Close()
	<-done
}
