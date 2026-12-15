package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteFailed(t *testing.T) {
	downloadRoot = t.TempDir()
	path := filepath.Join(downloadRoot, "partial")
	job := cleanupJob{GID: "0123456789abcdef", Dir: downloadRoot, Status: "error", TotalLength: "10", CompletedLength: "3"}
	job.Files = append(job.Files, struct{ Path string }{path})
	write := func(p string) {
		t.Helper()
		if err := os.WriteFile(p, []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(path)
	write(path + ".aria2")
	write(path + ".other")
	live := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Method string }
		json.NewDecoder(r.Body).Decode(&req)
		var result any = []cleanupJob{}
		if req.Method == "aria2.tellActive" && live {
			result = []cleanupJob{job}
		}
		json.NewEncoder(w).Encode(map[string]any{"result": result})
	}))
	defer server.Close()
	endpoint = server.URL
	data, _ := json.Marshal([]cleanupJob{job})
	if err := saveSetting(filepath.Join(downloadRoot, ".aria2-web-failed"), data); err != nil {
		t.Fatal(err)
	}
	if err := loadFailures(); err != nil {
		t.Fatal(err)
	}
	if _, err := deleteFailed(job.GID); err == nil {
		t.Fatal("deleted active file")
	}
	live = false
	if _, err := deleteFailed(job.GID); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, path + ".aria2"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal(p)
		}
	}
	if _, err := os.Stat(path + ".other"); err != nil {
		t.Fatal(err)
	}
	if len(archived) != 0 {
		t.Fatal("history retained")
	}
	write(path)
	if removePartial(job) == nil {
		t.Fatal("deleted without control file")
	}
	write(path + ".aria2")
	job.CompletedLength = "10"
	if removePartial(job) == nil {
		t.Fatal("deleted completed file")
	}
	job.CompletedLength = "3"
	outside := t.TempDir()
	job.Dir = outside
	job.Files[0].Path = filepath.Join(outside, "other")
	write(job.Files[0].Path)
	write(job.Files[0].Path + ".aria2")
	if removePartial(job) == nil {
		t.Fatal("escaped root")
	}
}
