package service

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/staredge-studio/star-panel/internal/config"
	"github.com/staredge-studio/star-panel/internal/sudo"
)

const MaxEditableBytes = 2 * 1024 * 1024

var textExtensions = map[string]bool{
	".txt": true, ".md": true, ".py": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true,
	".json": true, ".yaml": true, ".yml": true, ".toml": true, ".ini": true, ".conf": true,
	".cfg": true, ".env": true, ".sh": true, ".bash": true, ".zsh": true, ".ps1": true,
	".caddy": true, ".service": true, ".socket": true, ".timer": true, ".target": true,
	".mount": true, ".nginx": true, ".html": true, ".htm": true, ".css": true, ".scss": true,
	".xml": true, ".svg": true, ".sql": true, ".go": true, ".rs": true, ".c": true, ".cpp": true,
	".h": true, ".hpp": true, ".java": true, ".rb": true, ".php": true, ".dockerfile": true,
	".gitignore": true, ".log": true, ".csv": true, ".properties": true, ".lock": true,
}

var textBasenames = map[string]bool{
	"Caddyfile": true, "Dockerfile": true, "Makefile": true, "Procfile": true,
	"LICENSE": true, "README": true, ".bashrc": true, ".zshrc": true,
	".profile": true, "hosts": true, "fstab": true, "crontab": true,
}

type FileEntry struct {
	Name          string  `json:"name"`
	Path          string  `json:"path"`
	IsDir         bool    `json:"is_dir"`
	IsSymlink     bool    `json:"is_symlink"`
	SymlinkTarget string  `json:"symlink_target"`
	Size          int64   `json:"size"`
	Modified      float64 `json:"modified"`
	Mode          string  `json:"mode"`
	Octal         string  `json:"octal"`
	UID           uint32  `json:"uid"`
	GID           uint32  `json:"gid"`
	Mime          string  `json:"mime"`
	Ext           string  `json:"ext"`
	IsEditable    bool    `json:"is_editable"`
	IsImage       bool    `json:"is_image"`
}

func DefaultBrowsePath() string {
	if runtime.GOOS == "windows" {
		if h, err := os.UserHomeDir(); err == nil {
			return h
		}
		return `C:\`
	}
	return "/"
}

func NormalizePath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return DefaultBrowsePath()
	}
	return config.ExpandPath(s)
}

func enrichFileFlags(name string, isDir bool) (mimeType, ext string, isEditable, isImage bool) {
	ext = strings.ToLower(filepath.Ext(name))
	if isDir {
		return "inode/directory", ext, false, false
	}
	mimeType = mime.TypeByExtension(ext)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	} else if idx := strings.Index(mimeType, ";"); idx >= 0 {
		mimeType = strings.TrimSpace(mimeType[:idx])
	}
	isEditable = textExtensions[ext] ||
		textBasenames[name] ||
		strings.HasPrefix(mimeType, "text/") ||
		mimeType == "application/json" ||
		mimeType == "application/xml" ||
		mimeType == "application/javascript" ||
		mimeType == "application/x-sh"
	isImage = strings.HasPrefix(mimeType, "image/")
	return mimeType, ext, isEditable, isImage
}

func FormatFileEntry(fullPath string) FileEntry {
	name := filepath.Base(fullPath)
	if name == "" || name == "." {
		name = fullPath
	}
	lfi, err := os.Lstat(fullPath)
	if err != nil {
		mimeType, ext, isEd, isImg := enrichFileFlags(name, false)
		return FileEntry{
			Name: name, Path: fullPath, Mode: "----------", Octal: "0000",
			Mime: mimeType, Ext: ext, IsEditable: isEd, IsImage: isImg,
		}
	}
	isSymlink := lfi.Mode()&os.ModeSymlink != 0
	symTarget := ""
	targetFI := lfi
	if isSymlink {
		symTarget, _ = os.Readlink(fullPath)
		if st, err := os.Stat(fullPath); err == nil {
			targetFI = st
		}
	}
	isDir := targetFI.IsDir()
	size := int64(0)
	if !isDir {
		size = targetFI.Size()
	}
	uid, gid := extractUIDGID(lfi)
	octal := fmt.Sprintf("%04o", lfi.Mode().Perm())
	mimeType, ext, isEd, isImg := enrichFileFlags(name, isDir)

	return FileEntry{
		Name:          name,
		Path:          fullPath,
		IsDir:         isDir,
		IsSymlink:     isSymlink,
		SymlinkTarget: symTarget,
		Size:          size,
		Modified:      float64(targetFI.ModTime().UnixNano()) / 1e9,
		Mode:          lfi.Mode().String(),
		Octal:         octal,
		UID:           uid,
		GID:           gid,
		Mime:          mimeType,
		Ext:           ext,
		IsEditable:    isEd,
		IsImage:       isImg,
	}
}

// DumpDirectoryEntriesJSON is invoked by the internal sudo helper subcommand (`__internal-list-dir`).
func DumpDirectoryEntriesJSON(dir string, showHidden bool) (string, error) {
	des, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	entries := make([]FileEntry, 0, len(des))
	for _, de := range des {
		if !showHidden && strings.HasPrefix(de.Name(), ".") {
			continue
		}
		entries = append(entries, FormatFileEntry(filepath.Join(dir, de.Name())))
	}
	b, err := json.Marshal(entries)
	return string(b), err
}

func sudoListDir(target string, showHidden bool, sudoCtx *sudo.Context) ([]FileEntry, error) {
	exe, err := os.Executable()
	if err == nil && exe != "" {
		flag := "0"
		if showHidden {
			flag = "1"
		}
		res := sudo.RunPrivileged([]string{exe, "__internal-list-dir", target, flag}, sudoCtx, "", nil, 15*time.Second)
		if res.ExitCode == 0 {
			var entries []FileEntry
			if err := json.Unmarshal([]byte(strings.TrimSpace(res.Stdout)), &entries); err == nil {
				return entries, nil
			}
		}
	}
	// Fallback using `sudo ls -1A` + `sudo stat`
	lsArgs := []string{"ls", "-1"}
	if showHidden {
		lsArgs = append(lsArgs, "-A")
	}
	lsArgs = append(lsArgs, target)
	res := sudo.RunPrivileged(lsArgs, sudoCtx, "", nil, 15*time.Second)
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = fmt.Sprintf("Permission denied: %s", target)
		}
		return nil, errors.New(msg)
	}
	entries := make([]FileEntry, 0)
	for _, name := range strings.Split(res.Stdout, "\n") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		full := filepath.Join(target, name)
		mimeType, ext, isEd, isImg := enrichFileFlags(name, false)
		entries = append(entries, FileEntry{
			Name: name, Path: full, Mode: "----------", Octal: "0000",
			Mime: mimeType, Ext: ext, IsEditable: isEd, IsImage: isImg,
		})
	}
	return entries, nil
}

func buildBreadcrumbs(target string) ([]map[string]string, any) {
	crumbs := make([]map[string]string, 0)
	if runtime.GOOS == "windows" {
		crumbs = append(crumbs, map[string]string{"name": "Drives", "path": "__drives__"})
		vol := filepath.VolumeName(target)
		rest := strings.TrimPrefix(target, vol)
		rest = strings.TrimLeft(rest, `\/`)
		root := vol + `\`
		if vol != "" {
			crumbs = append(crumbs, map[string]string{"name": root, "path": root})
		}
		acc := root
		if rest != "" {
			for _, part := range strings.Split(rest, string(os.PathSeparator)) {
				if part == "" {
					continue
				}
				acc = filepath.Join(acc, part)
				crumbs = append(crumbs, map[string]string{"name": part, "path": acc})
			}
		}
		parent := filepath.Dir(target)
		if parent == target {
			return crumbs, "__drives__"
		}
		return crumbs, parent
	}

	crumbs = append(crumbs, map[string]string{"name": "/", "path": "/"})
	trimmed := strings.TrimPrefix(filepath.Clean(target), "/")
	if trimmed != "" {
		acc := "/"
		for _, part := range strings.Split(trimmed, "/") {
			if part == "" {
				continue
			}
			acc = filepath.Join(acc, part)
			crumbs = append(crumbs, map[string]string{"name": part, "path": acc})
		}
	}
	parent := filepath.Dir(target)
	if parent == target {
		return crumbs, nil
	}
	return crumbs, parent
}

func ListDirectory(pathStr string, showHidden bool, sudoCtx *sudo.Context) (map[string]any, error) {
	if runtime.GOOS == "windows" && pathStr == "__drives__" {
		return map[string]any{
			"path":        "__drives__",
			"parent":      nil,
			"breadcrumbs": []map[string]string{{"name": "This PC", "path": "__drives__"}},
			"entries":     listWindowsDrives(),
			"platform":    "windows",
		}, nil
	}

	target := NormalizePath(pathStr)
	entries := make([]FileEntry, 0)

	des, err := os.ReadDir(target)
	if err != nil {
		if os.IsPermission(err) && sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
			entries, err = sudoListDir(target, showHidden, sudoCtx)
			if err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	} else {
		for _, de := range des {
			if !showHidden && strings.HasPrefix(de.Name(), ".") {
				continue
			}
			entries = append(entries, FormatFileEntry(filepath.Join(target, de.Name())))
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	crumbs, parent := buildBreadcrumbs(target)
	return map[string]any{
		"path":        target,
		"parent":      parent,
		"breadcrumbs": crumbs,
		"entries":     entries,
		"platform":    runtime.GOOS,
	}, nil
}

func ReadTextFile(pathStr string, sudoCtx *sudo.Context) (map[string]any, error) {
	target := NormalizePath(pathStr)
	var (
		raw      []byte
		size     int64
		modified float64
	)

	fi, err := os.Stat(target)
	if err != nil {
		if os.IsPermission(err) && sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
			stRes := sudo.RunPrivileged([]string{"stat", "-c", "%s %Y", target}, sudoCtx, "", nil, 5*time.Second)
			if stRes.ExitCode != 0 {
				return nil, errors.New(strings.TrimSpace(stRes.Stderr))
			}
			fields := strings.Fields(stRes.Stdout)
			if len(fields) >= 2 {
				size, _ = strconv.ParseInt(fields[0], 10, 64)
				modified, _ = strconv.ParseFloat(fields[1], 64)
			}
			if size > MaxEditableBytes {
				return nil, fmt.Errorf("File is too large for inline editor (%d bytes; max %d bytes).", size, MaxEditableBytes)
			}
			catRes := sudo.RunPrivilegedBytes([]string{"cat", target}, sudoCtx, nil, 15*time.Second)
			if catRes.ExitCode != 0 {
				return nil, errors.New(strings.TrimSpace(string(catRes.Stderr)))
			}
			raw = catRes.Stdout
		} else {
			return nil, err
		}
	} else {
		if fi.IsDir() {
			return nil, fmt.Errorf("File not found: %s", target)
		}
		size = fi.Size()
		modified = float64(fi.ModTime().UnixNano()) / 1e9
		if size > MaxEditableBytes {
			return nil, fmt.Errorf("File is too large for inline editor (%d bytes; max %d bytes). Download it instead.", size, MaxEditableBytes)
		}
		raw, err = os.ReadFile(target)
		if err != nil {
			if os.IsPermission(err) && sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
				catRes := sudo.RunPrivilegedBytes([]string{"cat", target}, sudoCtx, nil, 15*time.Second)
				if catRes.ExitCode != 0 {
					return nil, errors.New(strings.TrimSpace(string(catRes.Stderr)))
				}
				raw = catRes.Stdout
			} else {
				return nil, err
			}
		}
	}

	probeLen := len(raw)
	if probeLen > 8192 {
		probeLen = 8192
	}
	if bytes.IndexByte(raw[:probeLen], 0) >= 0 {
		return nil, errors.New("Binary file cannot be opened in text editor")
	}

	encoding := "utf-8"
	content := ""
	if utf8.Valid(raw) {
		content = string(raw)
	} else {
		encoding = "latin-1"
		runes := make([]rune, len(raw))
		for i, b := range raw {
			runes[i] = rune(b)
		}
		content = string(runes)
	}

	return map[string]any{
		"path":     target,
		"name":     filepath.Base(target),
		"size":     size,
		"encoding": encoding,
		"content":  content,
		"modified": modified,
	}, nil
}

func WriteTextFile(pathStr, content string, sudoCtx *sudo.Context) (map[string]any, error) {
	target := NormalizePath(pathStr)
	if err := sudo.WritePrivilegedText(target, content, sudoCtx); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(target); err == nil {
		return map[string]any{"path": target, "size": fi.Size(), "modified": float64(fi.ModTime().UnixNano()) / 1e9}, nil
	}
	return map[string]any{"path": target, "size": len(content), "modified": 0}, nil
}

func CreateFileEntry(parentPath, name string, isDir bool, sudoCtx *sudo.Context) (FileEntry, error) {
	clean := strings.TrimSpace(name)
	if clean == "" || strings.ContainsAny(clean, `/\`) || clean == "." || clean == ".." {
		return FileEntry{}, errors.New("Invalid file or directory name")
	}
	parent := NormalizePath(parentPath)
	target := filepath.Join(parent, clean)
	if _, err := os.Lstat(target); err == nil {
		return FileEntry{}, fmt.Errorf("Already exists: %s", target)
	}

	var err error
	if isDir {
		err = os.Mkdir(target, 0o755)
	} else {
		f, cerr := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if cerr == nil {
			_ = f.Close()
		}
		err = cerr
	}
	if err != nil {
		if os.IsPermission(err) && sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
			cmd := []string{"touch", target}
			if isDir {
				cmd = []string{"mkdir", target}
			}
			res := sudo.RunPrivileged(cmd, sudoCtx, "", nil, 10*time.Second)
			if res.ExitCode != 0 {
				return FileEntry{}, errors.New(strings.TrimSpace(res.Stderr))
			}
		} else {
			return FileEntry{}, err
		}
	}
	return FormatFileEntry(target), nil
}

func RenameFileEntry(pathStr, newName string, sudoCtx *sudo.Context) (FileEntry, error) {
	clean := strings.TrimSpace(newName)
	if clean == "" || strings.ContainsAny(clean, `/\`) || clean == "." || clean == ".." {
		return FileEntry{}, errors.New("Invalid target name")
	}
	src := NormalizePath(pathStr)
	dst := filepath.Join(filepath.Dir(src), clean)
	if _, err := os.Lstat(src); os.IsNotExist(err) {
		return FileEntry{}, fmt.Errorf("Not found: %s", src)
	}
	if _, err := os.Lstat(dst); err == nil {
		return FileEntry{}, fmt.Errorf("Destination already exists: %s", dst)
	}
	if err := os.Rename(src, dst); err != nil {
		if os.IsPermission(err) && sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
			res := sudo.RunPrivileged([]string{"mv", "-n", src, dst}, sudoCtx, "", nil, 10*time.Second)
			if res.ExitCode != 0 {
				return FileEntry{}, errors.New(strings.TrimSpace(res.Stderr))
			}
		} else {
			return FileEntry{}, err
		}
	}
	return FormatFileEntry(dst), nil
}

func copyFileRecursive(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		if err := os.MkdirAll(dst, fi.Mode().Perm()); err != nil {
			return err
		}
		des, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, de := range des {
			if err := copyFileRecursive(filepath.Join(src, de.Name()), filepath.Join(dst, de.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fi.Mode().Perm())
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func CopyOrMoveEntries(paths []string, destDir string, move bool, sudoCtx *sudo.Context) ([]string, error) {
	dstRoot := NormalizePath(destDir)
	fi, err := os.Stat(dstRoot)
	if err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("Destination is not a directory: %s", dstRoot)
	}
	results := make([]string, 0, len(paths))
	for _, p := range paths {
		src := NormalizePath(p)
		dst := filepath.Join(dstRoot, filepath.Base(src))
		if src == dst {
			continue
		}
		if _, err := os.Lstat(src); os.IsNotExist(err) {
			continue
		}
		if _, err := os.Lstat(dst); err == nil {
			return nil, fmt.Errorf("Destination already exists: %s", dst)
		}
		var opErr error
		if move {
			opErr = os.Rename(src, dst)
			if opErr != nil && !os.IsPermission(opErr) {
				// Cross-device move fallback
				if cerr := copyFileRecursive(src, dst); cerr == nil {
					opErr = os.RemoveAll(src)
				}
			}
		} else {
			opErr = copyFileRecursive(src, dst)
		}
		if opErr != nil {
			if os.IsPermission(opErr) && sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
				cmd := []string{"cp", "-a", src, dst}
				if move {
					cmd = []string{"mv", src, dst}
				}
				res := sudo.RunPrivileged(cmd, sudoCtx, "", nil, 30*time.Second)
				if res.ExitCode != 0 {
					return nil, errors.New(strings.TrimSpace(res.Stderr))
				}
			} else {
				return nil, opErr
			}
		}
		results = append(results, dst)
	}
	return results, nil
}

func DeleteFileEntries(paths []string, sudoCtx *sudo.Context) ([]string, error) {
	deleted := make([]string, 0, len(paths))
	for _, p := range paths {
		target := NormalizePath(p)
		if filepath.Dir(target) == target {
			return nil, fmt.Errorf("Refusing to delete filesystem root: %s", target)
		}
		if _, err := os.Lstat(target); os.IsNotExist(err) {
			continue
		}
		if err := os.RemoveAll(target); err != nil {
			if os.IsPermission(err) && sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
				res := sudo.RunPrivileged([]string{"rm", "-rf", target}, sudoCtx, "", nil, 20*time.Second)
				if res.ExitCode != 0 {
					return nil, errors.New(strings.TrimSpace(res.Stderr))
				}
			} else {
				return nil, err
			}
		}
		deleted = append(deleted, target)
	}
	return deleted, nil
}

func ChmodEntry(pathStr, octalMode string, recursive bool, sudoCtx *sudo.Context) (FileEntry, error) {
	target := NormalizePath(pathStr)
	modeClean := strings.TrimSpace(octalMode)
	modeVal, err := strconv.ParseUint(modeClean, 8, 32)
	if err != nil {
		return FileEntry{}, fmt.Errorf("Invalid octal mode: %s", octalMode)
	}
	fi, statErr := os.Stat(target)
	if statErr != nil && os.IsNotExist(statErr) {
		return FileEntry{}, fmt.Errorf("Not found: %s", target)
	}

	var chErr error
	if recursive && fi != nil && fi.IsDir() {
		chErr = filepath.Walk(target, func(p string, _ os.FileInfo, werr error) error {
			if werr != nil {
				return werr
			}
			return os.Chmod(p, os.FileMode(modeVal))
		})
	} else {
		chErr = os.Chmod(target, os.FileMode(modeVal))
	}
	if chErr != nil {
		if os.IsPermission(chErr) && sudoCtx != nil && sudoCtx.NeedsSudoPrefix() {
			cmd := []string{"chmod", modeClean, target}
			if recursive {
				cmd = []string{"chmod", "-R", modeClean, target}
			}
			res := sudo.RunPrivileged(cmd, sudoCtx, "", nil, 20*time.Second)
			if res.ExitCode != 0 {
				return FileEntry{}, errors.New(strings.TrimSpace(res.Stderr))
			}
		} else {
			return FileEntry{}, chErr
		}
	}
	return FormatFileEntry(target), nil
}

func CompressEntries(paths []string, archiveName, format string) (FileEntry, error) {
	if len(paths) == 0 {
		return FileEntry{}, errors.New("No files selected for compression")
	}
	first := NormalizePath(paths[0])
	parent := filepath.Dir(first)
	cleanName := filepath.Base(strings.TrimSpace(archiveName))
	if cleanName == "" || cleanName == "." || cleanName == string(os.PathSeparator) {
		if format == "zip" {
			cleanName = "archive.zip"
		} else {
			cleanName = "archive.tar.gz"
		}
	}
	if format == "zip" && !strings.HasSuffix(cleanName, ".zip") {
		cleanName += ".zip"
	}
	if format != "zip" && !strings.HasSuffix(cleanName, ".tar.gz") && !strings.HasSuffix(cleanName, ".tgz") {
		cleanName += ".tar.gz"
	}
	outPath := filepath.Join(parent, cleanName)

	if format == "zip" {
		outFile, err := os.Create(outPath)
		if err != nil {
			return FileEntry{}, err
		}
		zw := zip.NewWriter(outFile)
		for _, p := range paths {
			src := NormalizePath(p)
			baseParent := filepath.Dir(src)
			err := filepath.Walk(src, func(fp string, info os.FileInfo, werr error) error {
				if werr != nil || info.IsDir() {
					return werr
				}
				rel, err := filepath.Rel(baseParent, fp)
				if err != nil {
					return err
				}
				hdr, err := zip.FileInfoHeader(info)
				if err != nil {
					return err
				}
				hdr.Name = filepath.ToSlash(rel)
				hdr.Method = zip.Deflate
				w, err := zw.CreateHeader(hdr)
				if err != nil {
					return err
				}
				f, err := os.Open(fp)
				if err != nil {
					return err
				}
				defer f.Close()
				_, err = io.Copy(w, f)
				return err
			})
			if err != nil {
				_ = zw.Close()
				_ = outFile.Close()
				return FileEntry{}, err
			}
		}
		if err := zw.Close(); err != nil {
			_ = outFile.Close()
			return FileEntry{}, err
		}
		_ = outFile.Close()
		return FormatFileEntry(outPath), nil
	}

	outFile, err := os.Create(outPath)
	if err != nil {
		return FileEntry{}, err
	}
	gw := gzip.NewWriter(outFile)
	tw := tar.NewWriter(gw)
	for _, p := range paths {
		src := NormalizePath(p)
		baseParent := filepath.Dir(src)
		err := filepath.Walk(src, func(fp string, info os.FileInfo, werr error) error {
			if werr != nil {
				return werr
			}
			rel, err := filepath.Rel(baseParent, fp)
			if err != nil {
				return err
			}
			hdr, err := tar.FileInfoHeader(info, "")
			if err != nil {
				return err
			}
			hdr.Name = filepath.ToSlash(rel)
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			f, err := os.Open(fp)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(tw, f)
			return err
		})
		if err != nil {
			_ = tw.Close()
			_ = gw.Close()
			_ = outFile.Close()
			return FileEntry{}, err
		}
	}
	_ = tw.Close()
	_ = gw.Close()
	_ = outFile.Close()
	return FormatFileEntry(outPath), nil
}

func isWithinDir(baseDir, candidate string) bool {
	rel, err := filepath.Rel(baseDir, candidate)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return !filepath.IsAbs(rel)
}

func ExtractArchive(pathStr, destDir string) (map[string]any, error) {
	src := NormalizePath(pathStr)
	fi, err := os.Stat(src)
	if err != nil || fi.IsDir() {
		return nil, fmt.Errorf("Archive not found: %s", src)
	}
	targetDir := filepath.Dir(src)
	if strings.TrimSpace(destDir) != "" {
		targetDir = NormalizePath(destDir)
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, err
	}
	resolvedTarget, err := filepath.Abs(targetDir)
	if err != nil {
		resolvedTarget = targetDir
	}

	lower := strings.ToLower(filepath.Base(src))
	if strings.HasSuffix(lower, ".zip") {
		zr, err := zip.OpenReader(src)
		if err != nil {
			return nil, err
		}
		defer zr.Close()

		// Validate all entries before writing anything (ZipSlip protection)
		for _, f := range zr.File {
			destPath := filepath.Clean(filepath.Join(resolvedTarget, f.Name))
			if !isWithinDir(resolvedTarget, destPath) {
				return nil, fmt.Errorf("Blocked unsafe zip path traversal: %s", f.Name)
			}
		}
		for _, f := range zr.File {
			destPath := filepath.Clean(filepath.Join(resolvedTarget, f.Name))
			if f.FileInfo().IsDir() {
				_ = os.MkdirAll(destPath, 0o755)
				continue
			}
			_ = os.MkdirAll(filepath.Dir(destPath), 0o755)
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
			if err != nil {
				_ = rc.Close()
				return nil, err
			}
			_, err = io.Copy(out, rc)
			_ = rc.Close()
			_ = out.Close()
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"extracted_to": resolvedTarget}, nil
	}

	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") ||
		strings.HasSuffix(lower, ".tar") || strings.HasSuffix(lower, ".tar.bz2") {
		f, err := os.Open(src)
		if err != nil {
			return nil, err
		}
		defer f.Close()

		var reader io.Reader = f
		if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
			gz, err := gzip.NewReader(f)
			if err != nil {
				return nil, err
			}
			defer gz.Close()
			reader = gz
		} else if strings.HasSuffix(lower, ".tar.bz2") {
			reader = bzip2.NewReader(f)
		}

		tr := tar.NewReader(reader)
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			destPath := filepath.Clean(filepath.Join(resolvedTarget, hdr.Name))
			if !isWithinDir(resolvedTarget, destPath) {
				return nil, fmt.Errorf("Blocked unsafe tar path traversal: %s", hdr.Name)
			}
			switch hdr.Typeflag {
			case tar.TypeDir:
				_ = os.MkdirAll(destPath, 0o755)
			case tar.TypeReg:
				_ = os.MkdirAll(filepath.Dir(destPath), 0o755)
				out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o777)
				if err != nil {
					return nil, err
				}
				_, err = io.Copy(out, tr)
				_ = out.Close()
				if err != nil {
					return nil, err
				}
			}
		}
		return map[string]any{"extracted_to": resolvedTarget}, nil
	}

	return nil, errors.New("Unsupported archive format (supported: .zip, .tar, .tar.gz, .tgz, .tar.bz2)")
}

func SearchFileEntries(rootPath, query string, maxResults int) ([]FileEntry, error) {
	if maxResults <= 0 {
		maxResults = 100
	}
	root := NormalizePath(rootPath)
	fi, err := os.Stat(root)
	if err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("Directory not found: %s", root)
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return []FileEntry{}, nil
	}

	skipDirs := map[string]bool{
		".git": true, "node_modules": true, "__pycache__": true, ".venv": true, "proc": true, "sys": true,
	}
	matches := make([]FileEntry, 0)
	scanned := 0
	stopErr := errors.New("stop")

	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, werr error) error {
		if werr != nil || p == root {
			return nil
		}
		if d.IsDir() && skipDirs[d.Name()] {
			return filepath.SkipDir
		}
		scanned++
		if strings.Contains(strings.ToLower(d.Name()), q) {
			matches = append(matches, FormatFileEntry(p))
			if len(matches) >= maxResults {
				return stopErr
			}
		}
		if scanned > 25000 {
			return stopErr
		}
		return nil
	})
	return matches, nil
}

func FileProperties(pathStr string) (map[string]any, error) {
	target := NormalizePath(pathStr)
	fi, err := os.Stat(target)
	if err != nil {
		return nil, fmt.Errorf("Not found: %s", target)
	}
	entry := FormatFileEntry(target)
	b, _ := json.Marshal(entry)
	var m map[string]any
	_ = json.Unmarshal(b, &m)

	sha := ""
	if !fi.IsDir() && fi.Size() <= 50*1024*1024 {
		if f, err := os.Open(target); err == nil {
			h := sha256.New()
			_, _ = io.Copy(h, f)
			_ = f.Close()
			sha = hex.EncodeToString(h.Sum(nil))
		}
	}
	m["sha256"] = sha
	return m, nil
}
