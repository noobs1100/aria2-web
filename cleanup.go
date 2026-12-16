package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Failed jobs imported during an upgrade are kept out of aria2's input
// session so the upgrade cannot silently retry them.
var archived = map[string]json.RawMessage{}

type cleanupJob struct {
	GID, Status, Dir, TotalLength, CompletedLength string
	Files                                          []struct{ Path string }
}

func loadFailures() error {
	data, err := os.ReadFile(configFile(".aria2-web-failed"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var jobs []json.RawMessage
	if err = json.Unmarshal(data, &jobs); err != nil {
		return err
	}
	for _, raw := range jobs {
		var job cleanupJob
		if json.Unmarshal(raw, &job) != nil || job.Status != "error" || len(job.GID) != 16 {
			return errors.New("invalid failed download record")
		}
		archived[job.GID] = raw
	}
	return nil
}

func clearResult(id string) (json.RawMessage, error) {
	if found, err := clearZIPResult(id); found {
		return json.RawMessage(`"OK"`), err
	}
	if _, ok := archived[id]; !ok {
		result, err := rpc("removeDownloadResult", id)
		if err == nil {
			_, _ = rpc("saveSession")
		}
		return result, err
	}
	rest := []json.RawMessage{}
	for gid, data := range archived {
		if gid != id {
			rest = append(rest, data)
		}
	}
	data, err := json.Marshal(rest)
	if err != nil {
		return nil, err
	}
	if err = saveSetting(configFile(".aria2-web-failed"), data); err != nil {
		return nil, err
	}
	delete(archived, id)
	return json.RawMessage(`"OK"`), nil
}

func resultStatus(id string) (json.RawMessage, error) {
	if id != "" {
		for _, raw := range zipHistory {
			if completedZIP(raw) == id {
				return raw, nil
			}
		}
	}
	if raw, ok := archived[id]; ok {
		return raw, nil
	}
	return rpc("tellStatus", id, []string{"files", "status", "dir", "totalLength", "completedLength"})
}

func deleteFailed(id string) (json.RawMessage, error) {
	raw, err := resultStatus(id)
	if err != nil {
		return nil, err
	}
	var job cleanupJob
	if json.Unmarshal(raw, &job) != nil || job.Status != "error" || len(job.Files) != 1 || job.Files[0].Path == "" {
		return nil, errors.New("Only failed downloads with a known file can be deleted")
	}
	path := job.Files[0].Path
	// A later retry may now own the same partial file.
	keys := []string{"files", "dir"}
	for _, method := range []string{"tellWaiting", "tellActive"} {
		for offset := 0; ; offset += 500 {
			var list json.RawMessage
			if method == "tellActive" {
				list, err = rpc(method, keys)
			} else {
				list, err = rpc(method, offset, 500, keys)
			}
			if err != nil {
				return nil, err
			}
			var jobs []cleanupJob
			if err = json.Unmarshal(list, &jobs); err != nil {
				return nil, err
			}
			for _, other := range jobs {
				for _, file := range other.Files {
					if strings.EqualFold(file.Path, path) || strings.EqualFold(file.Path, path+".aria2") || (file.Path == "" && strings.EqualFold(job.Dir, other.Dir)) {
						return nil, errors.New("Another unfinished download may be using this file")
					}
				}
			}
			if method == "tellActive" || len(jobs) < 500 {
				break
			}
		}
	}
	if err = removePartial(job); err != nil {
		return nil, err
	}
	return clearResult(id)
}

func removePartial(job cleanupJob) error {
	path := job.Files[0].Path
	rel, err := filepath.Rel(downloadRoot, path)
	invalid := errors.New("Cannot safely identify the partial download. Files kept")
	if err != nil || !filepath.IsLocal(rel) || filepath.Clean(path) != path || filepath.Dir(path) != filepath.Clean(job.Dir) {
		return invalid
	}
	root, err := os.OpenRoot(downloadRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if strings.HasPrefix(part, ".") {
			return invalid
		}
	}
	for parent := filepath.Dir(rel); parent != "."; parent = filepath.Dir(parent) {
		info, e := root.Lstat(parent)
		if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return invalid
		}
	}
	total, _ := strconv.ParseUint(job.TotalLength, 10, 64)
	done, _ := strconv.ParseUint(job.CompletedLength, 10, 64)
	if total > 0 && done >= total {
		return invalid
	}
	// A failed request can point at a pre-existing file. Require the
	// matching aria2 control file before touching any payload.
	control := rel + ".aria2"
	marker, e := root.Lstat(control)
	if e != nil || !marker.Mode().IsRegular() {
		return invalid
	}
	info, e := root.Lstat(rel)
	if e == nil {
		if !info.Mode().IsRegular() {
			return invalid
		}
		if err = root.Remove(rel); err != nil {
			return err
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	return root.Remove(control)
}
