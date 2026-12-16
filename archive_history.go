package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const zipHistoryFile = ".aria2-web-completed-zips"

var zipHistory []json.RawMessage

func completedZIP(raw json.RawMessage) string {
	var job cleanupJob
	if json.Unmarshal(raw, &job) != nil || len(job.GID) != 16 || job.Status != "complete" || len(job.Files) != 1 {
		return ""
	}
	name := job.Files[0].Path
	relative, err := filepath.Rel(downloadRoot, name)
	if err != nil || !filepath.IsLocal(relative) || !strings.EqualFold(filepath.Ext(relative), ".zip") {
		return ""
	}
	return job.GID
}

func loadZIPHistory() error {
	data, err := os.ReadFile(configFile(zipHistoryFile))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &zipHistory)
}

func saveZIPHistory(results []json.RawMessage) error {
	data, err := json.Marshal(results)
	if err != nil {
		return err
	}
	if err = saveSetting(configFile(zipHistoryFile), data); err != nil {
		return err
	}
	zipHistory = results
	return nil
}

func mergeZIPHistory(stopped json.RawMessage) ([]json.RawMessage, error) {
	var results []json.RawMessage
	if err := json.Unmarshal(stopped, &results); err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	history := make([]json.RawMessage, 0, len(zipHistory))
	for _, raw := range results {
		if id := completedZIP(raw); id != "" && !seen[id] {
			seen[id] = true
			history = append(history, raw)
		}
	}
	for _, raw := range zipHistory {
		if id := completedZIP(raw); id != "" && !seen[id] && len(history) < 1000 {
			seen[id] = true
			history = append(history, raw)
			results = append(results, raw)
		}
	}
	if len(history) != len(zipHistory) || !sameZIPHistory(history, zipHistory) {
		if err := saveZIPHistory(history); err != nil {
			return nil, err
		}
	}
	return results, nil
}

func sameZIPHistory(a, b []json.RawMessage) bool {
	for i := range a {
		if string(a[i]) != string(b[i]) {
			return false
		}
	}
	return true
}

func clearZIPResult(id string) (bool, error) {
	if id == "" {
		return false, nil
	}
	for i, raw := range zipHistory {
		if completedZIP(raw) == id {
			next := append([]json.RawMessage{}, zipHistory[:i]...)
			next = append(next, zipHistory[i+1:]...)
			if _, err := rpc("removeDownloadResult", id); err != nil && !strings.Contains(err.Error(), "not found") {
				return true, err
			}
			return true, saveZIPHistory(next)
		}
	}
	return false, nil
}
