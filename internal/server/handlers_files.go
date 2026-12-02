package server

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/staredge-studio/star-panel/internal/security"
	"github.com/staredge-studio/star-panel/internal/service"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

func (s *Server) registerFilesRoutes() {
	s.mux.HandleFunc("GET /api/files/list", s.requireAuth(s.handleFilesList))
	s.mux.HandleFunc("GET /api/files/read", s.requireAuth(s.handleFilesRead))
	s.mux.HandleFunc("POST /api/files/write", s.requireAuth(s.handleFilesWrite))
	s.mux.HandleFunc("POST /api/files/create", s.requireAuth(s.handleFilesCreate))
	s.mux.HandleFunc("POST /api/files/rename", s.requireAuth(s.handleFilesRename))
	s.mux.HandleFunc("POST /api/files/copy", s.requireAuth(s.handleFilesCopy))
	s.mux.HandleFunc("POST /api/files/move", s.requireAuth(s.handleFilesMove))
	s.mux.HandleFunc("POST /api/files/delete", s.requireAuth(s.handleFilesDelete))
	s.mux.HandleFunc("POST /api/files/chmod", s.requireAuth(s.handleFilesChmod))
	s.mux.HandleFunc("POST /api/files/compress", s.requireAuth(s.handleFilesCompress))
	s.mux.HandleFunc("POST /api/files/extract", s.requireAuth(s.handleFilesExtract))
	s.mux.HandleFunc("GET /api/files/search", s.requireAuth(s.handleFilesSearch))
	s.mux.HandleFunc("GET /api/files/properties", s.requireAuth(s.handleFilesProperties))
	s.mux.HandleFunc("POST /api/files/upload", s.requireAuth(s.handleFilesUpload))
	s.mux.HandleFunc("GET /api/files/download", s.requireAuth(s.handleFilesDownload))
	s.mux.HandleFunc("GET /api/files/bookmarks", s.requireAuth(s.handleListBookmarks))
	s.mux.HandleFunc("POST /api/files/bookmarks", s.requireAuth(s.handleAddBookmark))
	s.mux.HandleFunc("DELETE /api/files/bookmarks/{bookmark_id}", s.requireAuth(s.handleDeleteBookmark))
}

func (s *Server) handleFilesList(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	pathStr := r.URL.Query().Get("path")
	showHidden := queryBool(r, "show_hidden", true)
	res, err := service.ListDirectory(pathStr, showHidden, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleFilesRead(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	pathStr := r.URL.Query().Get("path")
	if pathStr == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	res, err := service.ReadTextFile(pathStr, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleFilesWrite(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.WriteTextFile(body.Path, body.Content, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "files.write",
		fmt.Sprintf("%v", res["path"]), fmt.Sprintf("%v bytes", res["size"]), "ok")
	res["ok"] = true
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleFilesCreate(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
		IsDir  bool   `json:"is_dir"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	entry, err := service.CreateFileEntry(body.Parent, body.Name, body.IsDir, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	act := "files.create"
	if body.IsDir {
		act = "files.mkdir"
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, act, entry.Path, "", "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entry": entry})
}

func (s *Server) handleFilesRename(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Path    string `json:"path"`
		NewName string `json:"new_name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	entry, err := service.RenameFileEntry(body.Path, body.NewName, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "files.rename", body.Path, "-> "+entry.Path, "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entry": entry})
}

func (s *Server) handleFilesCopy(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Paths   []string `json:"paths"`
		DestDir string   `json:"dest_dir"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.CopyOrMoveEntries(body.Paths, body.DestDir, false, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "files.copy", body.DestDir, fmt.Sprintf("%d item(s)", len(res)), "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": res})
}

func (s *Server) handleFilesMove(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Paths   []string `json:"paths"`
		DestDir string   `json:"dest_dir"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.CopyOrMoveEntries(body.Paths, body.DestDir, true, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "files.move", body.DestDir, fmt.Sprintf("%d item(s)", len(res)), "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": res})
}

func (s *Server) handleFilesDelete(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Paths []string `json:"paths"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	deleted, err := service.DeleteFileEntries(body.Paths, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	preview := deleted
	if len(preview) > 3 {
		preview = preview[:3]
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "files.delete", strings.Join(preview, ", "), fmt.Sprintf("Deleted %d item(s)", len(deleted)), "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": deleted})
}

func (s *Server) handleFilesChmod(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Path      string `json:"path"`
		Mode      string `json:"mode"`
		Recursive bool   `json:"recursive"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	entry, err := service.ChmodEntry(body.Path, body.Mode, body.Recursive, sudo.GetContext(user.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "files.chmod", body.Path, fmt.Sprintf("mode=%s recursive=%v", body.Mode, body.Recursive), "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entry": entry})
}

func (s *Server) handleFilesCompress(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Paths       []string `json:"paths"`
		ArchiveName string   `json:"archive_name"`
		Format      string   `json:"format"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Format == "" {
		body.Format = "zip"
	}
	entry, err := service.CompressEntries(body.Paths, body.ArchiveName, body.Format)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "files.compress", entry.Path, "", "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entry": entry})
}

func (s *Server) handleFilesExtract(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Path    string `json:"path"`
		DestDir string `json:"dest_dir"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	res, err := service.ExtractArchive(body.Path, body.DestDir)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "files.extract", body.Path, fmt.Sprintf("%v", res["extracted_to"]), "ok")
	res["ok"] = true
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleFilesSearch(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	pathStr := r.URL.Query().Get("path")
	q := r.URL.Query().Get("q")
	if pathStr == "" || q == "" {
		writeError(w, http.StatusBadRequest, "path and q are required")
		return
	}
	res, err := service.SearchFileEntries(pathStr, q, 100)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": res})
}

func (s *Server) handleFilesProperties(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	pathStr := r.URL.Query().Get("path")
	res, err := service.FileProperties(pathStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleFilesUpload(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	destDir := service.NormalizePath(r.FormValue("dest_dir"))
	fi, err := os.Stat(destDir)
	if err != nil || !fi.IsDir() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Target directory not found: %s", destDir))
		return
	}
	files := r.MultipartForm.File["files"]
	uploaded := make([]string, 0, len(files))
	for _, fh := range files {
		safeName := filepath.Base(fh.Filename)
		if safeName == "" || safeName == "." {
			safeName = "upload.bin"
		}
		src, err := fh.Open()
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		dest := filepath.Join(destDir, safeName)
		out, err := os.Create(dest)
		if err != nil {
			_ = src.Close()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		_, err = io.Copy(out, src)
		_ = src.Close()
		_ = out.Close()
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		uploaded = append(uploaded, dest)
	}
	s.DB.RecordAudit(user.Username, user.AuthMethod, user.IPAddress, "files.upload", destDir, fmt.Sprintf("Uploaded %d file(s)", len(uploaded)), "ok")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "uploaded": uploaded})
}

func (s *Server) handleFilesDownload(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	target := service.NormalizePath(r.URL.Query().Get("path"))
	fi, err := os.Stat(target)
	if err != nil || fi.IsDir() {
		writeError(w, http.StatusNotFound, "File not found")
		return
	}
	disp := "attachment"
	if queryBool(r, "inline", false) {
		disp = "inline"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, filepath.Base(target)))
	http.ServeFile(w, r, target)
}

func (s *Server) handleListBookmarks(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	out := make([]map[string]any, 0)
	rows, err := s.DB.SQL().Query("SELECT id, name, path, icon, created_at FROM file_bookmarks ORDER BY id ASC")
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			var name, p, icon string
			var createdAt float64
			if rows.Scan(&id, &name, &p, &icon, &createdAt) == nil {
				out = append(out, map[string]any{"id": id, "name": name, "path": p, "icon": icon, "created_at": createdAt})
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookmarks": out})
}

func (s *Server) handleAddBookmark(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	var body struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Icon string `json:"icon"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Icon == "" {
		body.Icon = "folder"
	}
	res, err := s.DB.SQL().Exec(
		"INSERT OR REPLACE INTO file_bookmarks (name, path, icon, created_at) VALUES (?, ?, ?, ?)",
		strings.TrimSpace(body.Name), strings.TrimSpace(body.Path), body.Icon, float64(time.Now().UnixNano())/1e9,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

func (s *Server) handleDeleteBookmark(w http.ResponseWriter, r *http.Request, user *security.AuthUser) {
	id, err := strconv.ParseInt(r.PathValue("bookmark_id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid bookmark id")
		return
	}
	_, _ = s.DB.SQL().Exec("DELETE FROM file_bookmarks WHERE id = ?", id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
