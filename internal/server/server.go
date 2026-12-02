package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/staredge-studio/star-panel/internal/config"
	"github.com/staredge-studio/star-panel/internal/database"
	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/web"
)

// Server wires all Star Panel API routes, WebSockets, background telemetry, and embedded SPA.
type Server struct {
	DB       *database.Database
	Version  string
	mux      *http.ServeMux
	upgrader websocket.Upgrader
	stopCh   chan struct{}
	stopOnce sync.Once
	distFS   fs.FS
}

func New(db *database.Database, version string) *Server {
	distFS, _ := web.DistFS()
	s := &Server{
		DB:      db,
		Version: version,
		mux:     http.NewServeMux(),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
		stopCh: make(chan struct{}),
		distFS: distFS,
	}
	s.registerRoutes()
	s.startBackgroundSampler()
	return s
}

func (s *Server) startBackgroundSampler() {
	go func() {
		service.Telemetry.Sample()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				service.Telemetry.Sample()
			case <-s.stopCh:
				return
			}
		}
	}()
}

func (s *Server) Close() {
	s.stopOnce.Do(func() { close(s.stopCh) })
}

func (s *Server) Handler() http.Handler {
	cfg := config.GetSettings()
	var h http.Handler = s.mux
	if cfg.DevCORS {
		h = corsMiddleware(h)
	}
	return h
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "http://localhost:5173" || origin == "http://127.0.0.1:5173" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, PATCH, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "star-panel", "version": s.Version})
	})

	s.registerAuthRoutes()
	s.registerSystemRoutes()
	s.registerFilesRoutes()
	s.registerTerminalRoutes()
	s.registerCaddyRoutes()
	s.registerContainerRoutes()
	s.registerSystemdRoutes()
	s.registerPackagesRoutes()
	s.registerCronRoutes()
	s.registerToolsRoutes()

	// Fallback SPA & embedded static asset handler
	s.mux.HandleFunc("/", s.handleSPA)
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "API endpoint not found")
		return
	}
	if s.distFS == nil {
		writeJSON(w, http.StatusOK, map[string]string{
			"name": "Star Panel API",
			"hint": "Frontend bundle not built yet.",
		})
		return
	}

	reqPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if reqPath != "" && reqPath != "." {
		if f, err := s.distFS.Open(reqPath); err == nil {
			fi, statErr := f.Stat()
			if statErr == nil && !fi.IsDir() {
				defer f.Close()
				ext := strings.ToLower(filepath.Ext(reqPath))
				if ct := mime.TypeByExtension(ext); ct != "" {
					w.Header().Set("Content-Type", ct)
				} else if ext == ".ico" {
					w.Header().Set("Content-Type", "image/x-icon")
				}
				if strings.HasPrefix(reqPath, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				if rs, ok := f.(io.ReadSeeker); ok {
					http.ServeContent(w, r, fi.Name(), fi.ModTime(), rs)
					return
				}
				_, _ = io.Copy(w, f)
				return
			}
			_ = f.Close()
		}
	}

	// SPA fallback -> index.html
	idx, err := fs.ReadFile(s.distFS, "index.html")
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]string{"name": "Star Panel API"})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(idx)
}

// ---- Common HTTP & Auth helpers ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 16*1024*1024))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	return json.Unmarshal(body, dst)
}

func (s *Server) requireAuth(next func(w http.ResponseWriter, r *http.Request, user *security.AuthUser)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := security.ExtractOptionalUser(r, s.DB)
		if user == nil {
			writeError(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		next(w, r, user)
	}
}

func queryInt(r *http.Request, key string, def, minVal, maxVal int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if minVal != 0 && v < minVal {
		v = minVal
	}
	if maxVal != 0 && v > maxVal {
		v = maxVal
	}
	return v
}

func queryBool(r *http.Request, key string, def bool) bool {
	raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get(key)))
	if raw == "" {
		return def
	}
	return raw == "1" || raw == "true" || raw == "yes"
}

func (s *Server) upgradeAuthedWS(w http.ResponseWriter, r *http.Request) (*websocket.Conn, *security.AuthUser, bool) {
	user := security.ExtractOptionalUser(r, s.DB)
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return nil, nil, false
	}
	if user == nil {
		_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(4401, "unauthorized"))
		_ = conn.Close()
		return nil, nil, false
	}
	return conn, user, true
}

type safeWS struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (sw *safeWS) WriteJSON(v any) error {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	_ = sw.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return sw.conn.WriteJSON(v)
}

// Shutdown gracefully stops HTTP server and background sampler.
func Shutdown(ctx context.Context, httpSrv *http.Server, s *Server) error {
	s.Close()
	return httpSrv.Shutdown(ctx)
}

func caddyErrStatus(err error) int {
	var permErr *service.ErrCaddyPermission
	if errors.As(err, &permErr) {
		return http.StatusForbidden
	}
	var nfErr *service.ErrCaddyNotFound
	if errors.As(err, &nfErr) {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}
