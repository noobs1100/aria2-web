package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

//go:embed docs.html
var docs []byte

var password, keyPath string
var keyLock sync.RWMutex
var keys = map[string]string{}

func initAccess(root string) {
	password = os.Getenv("ARIA2_WEB_PASSWORD")
	if password == "" {
		password = rand.Text()
		log.Printf("Web login admin / %s (temporary password)", password)
	}
	keyPath = filepath.Join(root, ".aria2-web-keys")
	data, err := os.ReadFile(keyPath)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	if json.Unmarshal(data, &keys) != nil || keys == nil {
		log.Fatal("Invalid API key file")
	}
}

func authorized(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/api" {
		header := r.Header.Get("Authorization")
		if strings.HasPrefix(header, "Bearer ") {
			hash := fmt.Sprintf("%x", sha256.Sum256([]byte(header[7:])))
			keyLock.RLock()
			_, ok := keys[hash]
			keyLock.RUnlock()
			if ok {
				return true
			}
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
	} else {
		user, p, ok := r.BasicAuth()
		if ok && user == "admin" && subtle.ConstantTimeCompare([]byte(p), []byte(password)) == 1 {
			return true
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="aria2-web"`)
	}
	http.Error(w, "Unauthorized", 401)
	return false
}

func manageKeys(w http.ResponseWriter, r *http.Request) {
	var req struct{ Action, Name, ID string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req) != nil {
		http.Error(w, "Invalid request", 400)
		return
	}
	keyLock.Lock()
	defer keyLock.Unlock()
	next := map[string]string{}
	for hash, name := range keys {
		next[hash] = name
	}
	secret := ""
	switch req.Action {
	case "create":
		name := strings.TrimSpace(req.Name)
		if name == "" || len(name) > 100 {
			http.Error(w, "Enter a key name up to 100 bytes", 400)
			return
		}
		secret = "aw_" + rand.Text() + rand.Text()
		next[fmt.Sprintf("%x", sha256.Sum256([]byte(secret)))] = name
	case "revoke":
		for hash := range next {
			if strings.HasPrefix(hash, req.ID) && len(req.ID) == 16 {
				delete(next, hash)
			}
		}
	case "list":
	default:
		http.Error(w, "Unknown key action", 400)
		return
	}
	if req.Action != "list" {
		data, _ := json.Marshal(next)
		tmp, err := os.CreateTemp(filepath.Dir(keyPath), ".keys-*")
		if err == nil {
			defer os.Remove(tmp.Name())
			_, err = tmp.Write(data)
			if closeErr := tmp.Close(); err == nil {
				err = closeErr
			}
			if err == nil {
				err = os.Rename(tmp.Name(), keyPath)
			}
		}
		if err != nil {
			http.Error(w, "Cannot save API keys", 500)
			return
		}
		keys = next
	}
	ids := map[string]string{}
	for hash, name := range keys {
		if len(hash) == 64 {
			ids[hash[:16]] = name
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"keys": ids, "secret": secret})
}
