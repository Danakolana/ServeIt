package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	maxDownloadSelections = 5000
	maxZipEntries         = 100000
	maxDownloadBytes      = int64(10 << 30)
	zipCopyBufferSize     = 256 << 10
)

var zipCopyBuffers = sync.Pool{New: func() any {
	buffer := make([]byte, zipCopyBufferSize)
	return &buffer
}}

var (
	errPathNotShared = errors.New("this path is not included in the share")
	errEntryChanged  = errors.New("a selected file changed before it could be packed")
	errNotRegular    = errors.New("only regular files and folders can be downloaded")
)

type zipEntry struct {
	abs      string
	rel      string
	resolved string
	name     string
	dir      bool
	size     int64
}

func downloadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	paths, err := readDownloadPaths(w, r)
	if err != nil {
		writeShareError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if r.URL.Query().Get("check") == "1" {
		if err := validateDownloadPaths(paths, nil); err != nil {
			writeShareError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeShareJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	entries, total, err := collectZipEntries(paths, nil)
	if err != nil {
		writeShareError(w, http.StatusBadRequest, err.Error())
		return
	}
	if r.URL.Query().Get("plan") == "1" {
		writeShareJSON(w, http.StatusOK, zipPlan(entries, total))
		return
	}
	writeZipDownload(w, entries, nil)
}

func shareDownloadHandler(w http.ResponseWriter, r *http.Request, token string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	shared, err := shareStore.GetActive(token)
	if err != nil {
		serveShareError(w, err)
		return
	}
	paths, err := readDownloadPaths(w, r)
	if err != nil {
		writeShareError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	allow := func(rel string) bool {
		return shareAllows(&shared, rel)
	}
	if r.URL.Query().Get("check") == "1" {
		if err := validateDownloadPaths(paths, allow); err != nil {
			writeShareError(w, downloadErrorStatus(err), err.Error())
			return
		}
		writeShareJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	entries, total, err := collectZipEntries(paths, allow)
	if err != nil {
		writeShareError(w, downloadErrorStatus(err), err.Error())
		return
	}
	if r.URL.Query().Get("plan") == "1" {
		writeShareJSON(w, http.StatusOK, zipPlan(entries, total))
		return
	}
	if shared.OneUse {
		if err := shareStore.BeginOneUse(token); err != nil {
			serveShareError(w, err)
			return
		}
	}
	if writeZipDownload(w, entries, allow) {
		if _, err := shareStore.Touch(token, "", true); err != nil {
			log.Printf("share ZIP activity update failed: %v", err)
		}
	}
}

func downloadErrorStatus(err error) int {
	if errors.Is(err, errPathNotShared) {
		return http.StatusForbidden
	}
	return http.StatusBadRequest
}

func validateDownloadPaths(paths []string, allow func(string) bool) error {
	if len(paths) == 0 {
		return errors.New("select at least one file or folder")
	}
	if len(paths) > maxDownloadSelections {
		return errors.New("too many selected items")
	}
	for _, raw := range paths {
		rel, err := cleanShareRel(raw, false)
		if err != nil || isShareStatePath(rel) || isHiddenPath(rel) {
			return fmt.Errorf("invalid path: %s", raw)
		}
		if allow != nil && !allow(rel) {
			return errPathNotShared
		}
		abs, err := secureResolve(rel)
		if err != nil {
			return errors.New("a selected path is no longer available")
		}
		info, err := os.Lstat(abs)
		if err != nil {
			return errors.New("a selected path is no longer available")
		}
		if info.Mode()&os.ModeSymlink == 0 && !info.IsDir() && !info.Mode().IsRegular() {
			return errNotRegular
		}
		if resolved, err := os.Stat(abs); err != nil || (!resolved.IsDir() && !resolved.Mode().IsRegular()) {
			return errNotRegular
		}
	}
	return nil
}

func zipPlan(entries []zipEntry, total int64) map[string]int64 {
	var files int64
	for _, entry := range entries {
		if !entry.dir {
			files++
		}
	}
	return map[string]int64{"files": files, "bytes": total}
}

func readDownloadPaths(w http.ResponseWriter, r *http.Request) ([]string, error) {
	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "application/json") {
		var body struct {
			Paths []string `json:"paths"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil {
			return nil, err
		}
		return body.Paths, nil
	}
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	return r.Form["path"], nil
}

func writeZipDownload(w http.ResponseWriter, entries []zipEntry, allow func(string) bool) bool {
	started, err := streamStoredZip(w, entries, allow)
	if err != nil && started {
		panic(http.ErrAbortHandler)
	}
	if err != nil {
		message := "A selected file disappeared before it could be packed."
		if errors.Is(err, errEntryChanged) {
			message = "A selected file changed before it could be packed."
		}
		writeShareError(w, http.StatusConflict, message)
		return false
	}
	return started
}

func streamStoredZip(w http.ResponseWriter, entries []zipEntry, allow func(string) bool) (bool, error) {
	var writer *zip.Writer
	started := false
	begin := func() {
		if started {
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="ServeIt.zip"`)
		w.Header().Set("Cache-Control", "no-store")
		writer = zip.NewWriter(w)
		started = true
	}
	for _, entry := range entries {
		if entry.dir {
			if _, err := recheckEntry(entry.rel, entry.resolved, allow); err != nil {
				return started, err
			}
			begin()
			header := &zip.FileHeader{Name: entry.name}
			header.Method = zip.Store
			header.SetMode(os.ModeDir | 0o755)
			if _, err := writer.CreateHeader(header); err != nil {
				return started, err
			}
			continue
		}
		file, info, err := openCheckedFile(entry.rel, entry.resolved, allow)
		if err != nil {
			return started, err
		}
		if info.Size() != entry.size {
			file.Close()
			return started, errEntryChanged
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			file.Close()
			return started, err
		}
		header.Name = entry.name
		header.Method = zip.Store
		header.UncompressedSize64 = uint64(entry.size)
		begin()
		part, err := writer.CreateHeader(header)
		if err != nil {
			file.Close()
			return started, err
		}
		buffer := zipCopyBuffers.Get().(*[]byte)
		copied, copyErr := io.CopyBuffer(part, io.LimitReader(file, entry.size), *buffer)
		zipCopyBuffers.Put(buffer)
		if copyErr != nil || copied != entry.size {
			file.Close()
			if copyErr != nil {
				return started, copyErr
			}
			return started, errEntryChanged
		}
		var extra [1]byte
		n, readErr := file.Read(extra[:])
		file.Close()
		if n > 0 {
			return started, errEntryChanged
		}
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return started, readErr
		}
	}
	if writer == nil {
		return false, errors.New("nothing available to download")
	}
	if err := writer.Close(); err != nil {
		return started, err
	}
	return started, nil
}

func collectZipEntries(paths []string, allow func(string) bool) ([]zipEntry, int64, error) {
	if len(paths) == 0 {
		return nil, 0, errors.New("select at least one file or folder")
	}
	if len(paths) > maxDownloadSelections {
		return nil, 0, errors.New("too many selected items")
	}
	seenPath := make(map[string]bool)
	seenName := make(map[string]bool)
	visitedDirs := make(map[string]bool)
	var entries []zipEntry
	var total int64
	add := func(entry zipEntry) error {
		if seenName[entry.name] {
			return nil
		}
		if len(entries) >= maxZipEntries {
			return errors.New("too many files in this download")
		}
		if !entry.dir && (entry.size < 0 || total > maxDownloadBytes-entry.size) {
			return errors.New("download exceeds the 10 GiB limit")
		}
		seenName[entry.name] = true
		entries = append(entries, entry)
		if !entry.dir {
			total += entry.size
		}
		return nil
	}
	var walk func(abs, prefix string) error
	walk = func(abs, prefix string) error {
		if visitedDirs[abs] {
			return nil
		}
		visitedDirs[abs] = true
		return filepath.WalkDir(abs, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return fmt.Errorf("a selected path is no longer available")
			}
			if path == abs {
				return nil
			}
			real, err := filepath.EvalSymlinks(path)
			if err != nil {
				return fmt.Errorf("a selected path is no longer available")
			}
			child, err := relInsideRoot(real)
			if err != nil {
				return err
			}
			if isHiddenPath(filepath.ToSlash(child)) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if isShareStatePath(child) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			suffix, err := filepath.Rel(abs, path)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(filepath.Join(prefix, suffix))
			// Use the canonical target path for rechecks. The walked path can
			// retain a symlinked root spelling on macOS, while EvalSymlinks
			// returns its /private/... spelling.
			linkRel := filepath.ToSlash(child)
			if allow != nil && (!allow(name) || !allow(filepath.ToSlash(child))) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			info, err := os.Stat(real)
			if err != nil {
				return fmt.Errorf("a selected path is no longer available")
			}
			if !info.IsDir() && !info.Mode().IsRegular() {
				return nil
			}
			if info.IsDir() {
				if d.Type()&os.ModeSymlink != 0 {
					if err := add(zipEntry{abs: real, rel: linkRel, resolved: filepath.ToSlash(child), name: strings.TrimSuffix(name, "/") + "/", dir: true}); err != nil {
						return err
					}
					return walk(real, name)
				}
				return add(zipEntry{abs: real, rel: linkRel, resolved: filepath.ToSlash(child), name: name + "/", dir: true})
			}
			return add(zipEntry{abs: real, rel: linkRel, resolved: filepath.ToSlash(child), name: name, size: info.Size()})
		})
	}
	for _, raw := range paths {
		rel, err := cleanShareRel(raw, false)
		if err != nil || isShareStatePath(rel) || isHiddenPath(rel) {
			return nil, 0, fmt.Errorf("invalid path: %s", raw)
		}
		if seenPath[rel] {
			continue
		}
		seenPath[rel] = true
		if allow != nil && !allow(rel) {
			return nil, 0, errPathNotShared
		}
		abs, err := secureResolve(rel)
		if err != nil {
			return nil, 0, errors.New("a selected path is no longer available")
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, 0, errors.New("a selected path is no longer available")
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return nil, 0, errNotRegular
		}
		resolvedRel, err := relInsideRoot(abs)
		if err != nil {
			return nil, 0, err
		}
		if allow != nil && resolvedRel != rel && !allow(resolvedRel) {
			return nil, 0, errPathNotShared
		}
		if !info.IsDir() {
			if err := add(zipEntry{abs: abs, rel: rel, resolved: resolvedRel, name: rel, size: info.Size()}); err != nil {
				return nil, 0, err
			}
			continue
		}
		if err := add(zipEntry{abs: abs, rel: rel, resolved: resolvedRel, name: rel + "/", dir: true}); err != nil {
			return nil, 0, err
		}
		if err := walk(abs, rel); err != nil {
			return nil, 0, err
		}
	}
	if len(entries) == 0 {
		return nil, 0, errors.New("nothing available to download")
	}
	return entries, total, nil
}

func recheckEntry(rel, resolved string, allow func(string) bool) (string, error) {
	if rel == "" {
		return "", nil
	}
	if isShareStatePath(rel) || isHiddenPath(rel) {
		return "", errors.New("a selected path is no longer available")
	}
	abs := filepath.Join(canonicalServedRoot(), filepath.FromSlash(rel))
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	child, err := relInsideRoot(real)
	if err != nil {
		return "", err
	}
	if resolved != "" && child != resolved {
		return "", errEntryChanged
	}
	if isShareStatePath(child) || isHiddenPath(child) {
		return "", errors.New("a selected path is no longer available")
	}
	if allow != nil && !allow(rel) && !allow(child) {
		return "", errPathNotShared
	}
	return child, nil
}

func openCheckedFile(rel, resolved string, allow func(string) bool) (*os.File, os.FileInfo, error) {
	child, err := recheckEntry(rel, resolved, allow)
	if err != nil {
		return nil, nil, err
	}
	if child == "" {
		return nil, nil, errors.New("a selected path is no longer available")
	}
	abs := filepath.Join(canonicalServedRoot(), filepath.FromSlash(child))
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errNotRegular
	}
	rootHandle, err := os.OpenRoot(canonicalServedRoot())
	if err != nil {
		return nil, nil, err
	}
	defer rootHandle.Close()
	file, err := rootHandle.Open(filepath.FromSlash(child))
	if err != nil {
		return nil, nil, err
	}
	opened, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		file.Close()
		return nil, nil, errEntryChanged
	}
	fresh, err := filepath.EvalSymlinks(abs)
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	freshRel, err := relInsideRoot(fresh)
	if err != nil || (allow != nil && !allow(freshRel)) || isShareStatePath(freshRel) || isHiddenPath(freshRel) {
		file.Close()
		if err == nil {
			err = errPathNotShared
		}
		return nil, nil, err
	}
	return file, opened, nil
}

func relInsideRoot(real string) (string, error) {
	within, err := filepath.Rel(canonicalServedRoot(), real)
	if err != nil || within == ".." || strings.HasPrefix(within, ".."+string(filepath.Separator)) || filepath.IsAbs(within) {
		return "", errors.New("a selected path escapes the served directory")
	}
	if within == "." {
		return "", nil
	}
	return filepath.ToSlash(within), nil
}
