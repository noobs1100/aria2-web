package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var downloadRoot string
var folderMu sync.Mutex

// folder names are relative to the operator's configured download root.
func destination(folder string, save bool) (string, error) {
	folderMu.Lock()
	defer folderMu.Unlock()
	settings := filepath.Join(downloadRoot, ".aria2-web-folder")
	if folder == "" && !save {
		data, e := os.ReadFile(settings)
		if e != nil && !os.IsNotExist(e) {
			return "", e
		}
		folder = string(data)
	}
	folder = strings.TrimSpace(strings.ReplaceAll(folder, "\\", "/"))
	if folder == "" {
		folder = "."
	}
	invalid := errors.New("Use a relative folder such as Videos/Series, or . for the download root")
	path := downloadRoot
	if folder != "." {
		for _, part := range strings.Split(folder, "/") {
			if part == "" || strings.HasPrefix(part, ".") || strings.ContainsAny(part, ":\r\n\x00") || strings.TrimRight(part, ". ") != part || !filepath.IsLocal(part) {
				return "", invalid
			}
			path = filepath.Join(path, part)
			if e := os.Mkdir(path, 0755); e != nil && !os.IsExist(e) {
				return "", e
			}
			info, e := os.Lstat(path)
			if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return "", invalid
			}
		}
	}
	if save {
		f, e := os.CreateTemp(downloadRoot, ".folder-*")
		if e != nil {
			return "", e
		}
		defer os.Remove(f.Name())
		_, e = f.WriteString(folder)
		if err := f.Close(); e == nil {
			e = err
		}
		if e != nil {
			return "", e
		}
		if e = os.Rename(f.Name(), settings); e != nil {
			return "", e
		}
	}
	return path, nil
}
