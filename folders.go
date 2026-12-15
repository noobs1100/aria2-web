package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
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
		if e := saveSetting(settings, []byte(folder)); e != nil {
			return "", e
		}
	}
	return path, nil
}

func saveSetting(settings string, data []byte) error {
	f, e := os.CreateTemp(downloadRoot, ".folder-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(data)
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), settings)
}

func locations(action, folder string) ([]string, error) {
	if action == "pinFolder" {
		if strings.TrimSpace(folder) == "" {
			return nil, errors.New("Enter a folder to save")
		}
		path, err := destination(folder, false)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(downloadRoot, path)
		if err != nil {
			return nil, err
		}
		folder = filepath.ToSlash(rel)
	}
	folderMu.Lock()
	defer folderMu.Unlock()
	file := filepath.Join(downloadRoot, ".aria2-web-locations")
	list := []string{}
	data, err := os.ReadFile(file)
	if err == nil {
		if err = json.Unmarshal(data, &list); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	switch action {
	case "pinFolder":
		if slices.Contains(list, folder) {
			return list, nil
		}
		list = append(list, folder)
	case "unpinFolder":
		list = slices.DeleteFunc(list, func(entry string) bool { return entry == folder })
	default:
		return list, nil
	}
	data, err = json.Marshal(list)
	if err != nil {
		return nil, err
	}
	return list, saveSetting(file, data)
}
