package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUpgradeState(t *testing.T) {
	oldRoot, oldConfig, oldSettings := downloadRoot, configRoot, settings
	defer func() { downloadRoot, configRoot, settings = oldRoot, oldConfig, oldSettings }()
	downloadRoot = t.TempDir()
	dir := t.TempDir()
	for _, name := range []string{".aria2-session", ".aria2-web-keys", ".aria2-web-folder", ".aria2-web-locations", ".aria2-web-failed", "movie.aria2"} {
		if err := os.WriteFile(filepath.Join(downloadRoot, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := setupConfig(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".aria2-session", ".aria2-web-keys", ".aria2-web-folder", ".aria2-web-locations", ".aria2-web-failed"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != name {
			t.Fatal(name, err)
		}
		if _, err = os.Stat(filepath.Join(downloadRoot, name)); !os.IsNotExist(err) {
			t.Fatal(name)
		}
	}
	if _, err := os.Stat(filepath.Join(downloadRoot, "movie.aria2")); err != nil {
		t.Fatal(err)
	}
}

func TestRateAndRouting(t *testing.T) {
	oldRoot, oldConfig, oldSettings, oldEndpoint := downloadRoot, configRoot, settings, endpoint
	defer func() { downloadRoot, configRoot, settings, endpoint = oldRoot, oldConfig, oldSettings, oldEndpoint }()
	downloadRoot = t.TempDir()
	configRoot = t.TempDir()
	var requests = make(chan map[string]string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Params []json.RawMessage }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		var options map[string]string
		if err := json.Unmarshal(req.Params[len(req.Params)-1], &options); err != nil {
			t.Error(err)
		}
		requests <- options
		w.Write([]byte(`{"result":"OK"}`))
	}))
	defer server.Close()
	endpoint = server.URL
	if _, err := configure(preferences{Speed: 200, Concurrent: 2, Categories: map[string]string{"mp4": "Movies"}}); err != nil {
		t.Fatal(err)
	}
	if o := <-requests; o["max-overall-download-limit"] != "204800" || o["max-concurrent-downloads"] != "2" {
		t.Fatal(o)
	}
	for _, name := range []string{"../wrong", "bad/name", "C:\\wrong", "hidden.torrent", ".aria2-session"} {
		if _, err := addWithOptions("https://example.org/file", "", name, 0); err == nil {
			t.Fatal(name)
		}
	}
	for _, folder := range []string{"", "Override"} {
		if _, err := addWithOptions("https://example.org/file", folder, "test.MP4", 25); err != nil {
			t.Fatal(err)
		}
		if folder == "" {
			folder = "Movies"
		}
		if o := <-requests; o["dir"] != filepath.Join(downloadRoot, folder) || o["max-download-limit"] != "25600" || o["out"] != "test.MP4" {
			t.Fatal(o)
		}
	}
}
