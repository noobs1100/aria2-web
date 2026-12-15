package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectLinks(t *testing.T) {
	downloadRoot = t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"result":"ok"}`))
	}))
	defer server.Close()
	endpoint = server.URL
	for _, link := range []string{"https://example.org/releases.zip?key=1", "http://example.org/file"} {
		if _, err := add(link, ""); err != nil {
			t.Error(err)
		}
	}
	for _, link := range []string{"file:///tmp/file", "ftp://example.org/file", "magnet:?xt=urn:btih:123", "https://example.org/x%2ETORRENT?q=1", "http:///missing"} {
		if _, err := add(link, ""); err == nil {
			t.Errorf("accepted %s", link)
		}
	}
}

func TestKeys(t *testing.T) {
	t.Setenv("ARIA2_WEB_PASSWORD", "test")
	root := t.TempDir()
	initAccess(root)
	request := func(path, body, secret string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("X-Aria-Web", "1")
		if secret == "admin" {
			r.SetBasicAuth("admin", "test")
		} else {
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		w := httptest.NewRecorder()
		serve(w, r)
		return w
	}
	w := request("/keys", `{"action":"create","name":"test"}`, "admin")
	var result struct {
		Keys   map[string]string
		Secret string
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Secret == "" {
		t.Fatal(w.Body)
	}
	keys = nil
	initAccess(root)
	if request("/keys", `{"action":"list"}`, result.Secret).Code != 401 {
		t.Fatal("key accessed admin page")
	}
	if request("/api", `{"action":"invalid"}`, result.Secret).Code != 400 {
		t.Fatal("key not accepted")
	}
	for id := range result.Keys {
		request("/keys", `{"action":"revoke","id":"`+id+`"}`, "admin")
	}
	if request("/api", `{"action":"list"}`, result.Secret).Code != 401 {
		t.Fatal("revoked key accepted")
	}
}

func TestDestination(t *testing.T) {
	downloadRoot = t.TempDir()
	for _, test := range []struct {
		input string
		save  bool
		want  string
	}{
		{"", false, "."}, {"Videos/Series", true, "Videos/Series"}, {"Music", false, "Music"}, {"", false, "Videos/Series"}, {".", false, "."}, {"", true, "."}, {"", false, "."},
	} {
		got, err := destination(test.input, test.save)
		if err != nil || got != filepath.Join(downloadRoot, test.want) {
			t.Fatalf("%q: %s %v", test.input, got, err)
		}
	}
	for _, bad := range []string{"../escape", "/root", "C:\\tmp", "a/../x", ".aria2-session"} {
		if _, err := destination(bad, false); err == nil {
			t.Error(bad)
		}
	}
	if os.Symlink(t.TempDir(), filepath.Join(downloadRoot, "link")) == nil {
		if _, err := destination("link/outside", false); err == nil {
			t.Error("followed link")
		}
	}
}

func TestSavedLocations(t *testing.T) {
	downloadRoot = t.TempDir()
	for _, name := range []string{"Movies", "Shows/Drama", "Movies"} {
		if _, err := locations("pinFolder", name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := locations("pinFolder", "../outside"); err == nil {
		t.Fatal("accepted traversal")
	}
	list, err := locations("folder", "")
	if err != nil || strings.Join(list, ",") != "Movies,Shows/Drama" {
		t.Fatal(list, err)
	}
	list, err = locations("unpinFolder", "Movies")
	if err != nil || len(list) != 1 || list[0] != "Shows/Drama" {
		t.Fatal(list, err)
	}
	if _, err = os.Stat(filepath.Join(downloadRoot, "Movies")); err != nil {
		t.Fatal(err)
	}
	if path, err := destination("", false); err != nil || path != downloadRoot {
		t.Fatal(path, err)
	}
}
