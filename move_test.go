package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMovePaused(t *testing.T) {
	downloadRoot = t.TempDir()
	path := filepath.Join(downloadRoot, "file")
	dst := filepath.Join(downloadRoot, "Movies", "file")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Method string }
		json.NewDecoder(r.Body).Decode(&req)
		var result any = "OK"
		switch req.Method {
		case "aria2.tellStatus":
			result = map[string]any{"status": "paused", "dir": downloadRoot, "completedLength": "4", "files": []map[string]string{{"path": path}}}
		case "aria2.changeOption", "aria2.saveSession":
		default:
			t.Errorf("unexpected %s", req.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"result": result})
	}))
	defer server.Close()
	endpoint = server.URL
	if err := os.Mkdir(filepath.Dir(dst), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{path, path + ".aria2", dst + ".aria2"} {
		if err := os.WriteFile(name, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := moveJob("id", "Movies"); err == nil {
		t.Fatal("overwrote control file")
	}
	for _, name := range []string{path, path + ".aria2", dst + ".aria2"} {
		if b, _ := os.ReadFile(name); string(b) != name {
			t.Fatal("failed rollback", name)
		}
	}
	os.Remove(dst + ".aria2")
	if _, err := moveJob("id", "Movies"); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", ".aria2"} {
		if b, _ := os.ReadFile(dst + suffix); string(b) != path+suffix {
			t.Fatal("move failed", suffix)
		}
	}
}
