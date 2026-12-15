package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var queueMu sync.Mutex

type moveStatus struct {
	Status, Dir, CompletedLength string
	Files                        []struct{ Path string }
}

func inspectJob(id string) (moveStatus, error) {
	var task moveStatus
	data, err := rpc("tellStatus", id, []string{"status", "dir", "files", "completedLength"})
	if err == nil {
		err = json.Unmarshal(data, &task)
	}
	return task, err
}

func moveJob(id, folder string) (result any, err error) {
	if strings.TrimSpace(folder) == "" {
		return nil, errors.New("Choose a destination folder")
	}
	target, err := destination(folder, false)
	if err != nil {
		return nil, err
	}
	t, err := inspectJob(id)
	if err != nil {
		return nil, err
	}
	if t.Status != "active" && t.Status != "waiting" && t.Status != "paused" {
		return nil, errors.New("Only unfinished downloads can move")
	}
	if filepath.Clean(t.Dir) == target {
		return id, nil
	}
	resume := t.Status != "paused"
	if resume {
		if _, err = rpc("pause", id); err != nil {
			return nil, err
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			t, err = inspectJob(id)
			if err != nil {
				return nil, err
			}
			if t.Status == "paused" {
				break
			}
			if t.Status != "active" && t.Status != "waiting" || time.Now().After(deadline) {
				return nil, errors.New("Could not pause for move. Check the queue")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	defer func() { _, _ = rpc("saveSession") }()
	defer func() {
		if resume {
			if _, e := rpc("unpause", id); e != nil && err == nil {
				err = errors.New("Moved but still paused. Select Resume")
			}
		}
	}()
	if len(t.Files) != 1 {
		return nil, errors.New("Expected one file")
	}
	path := t.Files[0].Path
	var moved [][2]string
	defer func() {
		if err != nil {
			for i := len(moved) - 1; i >= 0; i-- {
				pair := moved[i]
				if os.Rename(pair[1], pair[0]) != nil {
					resume = false
					err = errors.New("Move rollback failed. Check both folders before resuming")
				}
			}
		}
	}()
	if path != "" {
		rel, e := filepath.Rel(downloadRoot, t.Dir)
		if e != nil || !filepath.IsLocal(rel) || filepath.Dir(path) != filepath.Clean(t.Dir) || strings.HasPrefix(filepath.Base(path), ".") {
			return nil, errors.New("Invalid source folder or filename")
		}
		if _, e = destination(rel, false); e != nil {
			return nil, e
		}
		dst := filepath.Join(target, filepath.Base(path))
		for _, suffix := range []string{"", ".aria2"} {
			from, to := path+suffix, dst+suffix
			if _, e = os.Lstat(to); !os.IsNotExist(e) {
				return nil, errors.New("Destination already exists or is inaccessible")
			}
			info, e := os.Lstat(from)
			if os.IsNotExist(e) && t.CompletedLength == "0" {
				continue
			}
			if e != nil || !info.Mode().IsRegular() {
				return nil, errors.New("Partial file or resume data unavailable")
			}
			if e = os.Rename(from, to); e != nil {
				return nil, e
			}
			moved = append(moved, [2]string{from, to})
		}
	} else if t.CompletedLength != "0" {
		return nil, errors.New("Cannot locate partial download")
	}
	if _, err = rpc("changeOption", id, map[string]string{"dir": target}); err != nil {
		return nil, err
	}
	return id, nil
}
