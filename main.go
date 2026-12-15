package main

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

//go:embed index.html
var page []byte

//go:embed assets/icon.svg
var icon []byte

var client = http.Client{Timeout: 5 * time.Second}
var endpoint, token string

func rpc(method string, args ...any) (json.RawMessage, error) {
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "web", "method": "aria2." + method, "params": append([]any{token}, args...)})
	res, err := client.Post(endpoint, "application/json", bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("aria2 unavailable")
	}
	defer res.Body.Close()
	var response struct {
		Result json.RawMessage
		Error  *struct{ Message string }
	}
	if err = json.NewDecoder(res.Body).Decode(&response); err != nil {
		return nil, err
	}
	if response.Error != nil {
		return nil, errors.New(response.Error.Message)
	}
	return response.Result, nil
}

func add(raw, folder string) (json.RawMessage, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.HasSuffix(strings.ToLower(strings.TrimRight(u.Path, "/ ")), ".torrent") {
		return nil, errors.New("Enter a direct HTTP or HTTPS file URL. Torrents are disabled.")
	}
	dir, e := destination(folder, false)
	if e != nil {
		return nil, e
	}
	return rpc("addUri", []string{u.String()}, map[string]string{"dir": dir})
}

func action(name, id, raw, folder string) (any, error) {
	queueMu.Lock()
	defer queueMu.Unlock()
	if name == "move" {
		return moveJob(id, folder)
	}
	switch name {
	case "list":
		keys := []string{"gid", "dir", "status", "totalLength", "completedLength", "downloadSpeed", "files", "errorMessage"}
		active, e := rpc("tellActive", keys)
		if e != nil {
			return nil, e
		}
		waiting, e := rpc("tellWaiting", 0, 10000, keys)
		if e != nil {
			return nil, e
		}
		stopped, e := rpc("tellStopped", -1, 1000, keys)
		if e == nil && len(archived) > 0 {
			var results []json.RawMessage
			if e = json.Unmarshal(stopped, &results); e != nil {
				return nil, e
			}
			for _, raw := range archived {
				results = append(results, raw)
			}
			stopped, e = json.Marshal(results)
		}
		return []json.RawMessage{active, waiting, stopped}, e
	case "add":
		return add(raw, folder)
	case "pauseAll", "unpauseAll":
		return rpc(name)
	case "removeDownloadResult":
		return clearResult(id)
	case "pause", "unpause", "remove":
		return rpc(name, id)
	case "top":
		return rpc("changePosition", id, 0, "POS_SET")
	case "retry":
		data, e := resultStatus(id)
		if e != nil {
			return nil, e
		}
		var task struct {
			Status, Dir string
			Files       []struct{ Uris []struct{ URI string } }
		}
		if json.Unmarshal(data, &task) != nil || task.Status != "error" || len(task.Files) == 0 || len(task.Files[0].Uris) == 0 {
			return nil, errors.New("No failed URL to retry")
		}
		relative, e := filepath.Rel(downloadRoot, task.Dir)
		if e != nil {
			return nil, e
		}
		result, e := add(task.Files[0].Uris[0].URI, relative)
		if e == nil {
			_, e = clearResult(id)
		}
		return result, e
	}
	return nil, errors.New("Unknown action")
}

func serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	if !authorized(w, r) {
		return
	}
	if r.URL.Path == "/docs" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(docs)
		return
	}
	if r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
		return
	}
	if r.URL.Path == "/icon.svg" {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write(icon)
		return
	}
	if r.Method != "POST" || (r.URL.Path != "/api" && (r.Header.Get("X-Aria-Web") != "1" || (r.URL.Path != "/ui" && r.URL.Path != "/keys"))) {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/keys" {
		manageKeys(w, r)
		return
	}
	var req struct{ Action, ID, URL, Folder string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req) != nil {
		http.Error(w, "Invalid request", 400)
		return
	}
	if r.URL.Path == "/ui" && (req.Action == "folder" || req.Action == "saveFolder" || req.Action == "pinFolder" || req.Action == "unpinFolder") {
		saved, e := locations(req.Action, req.Folder)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		folder := ""
		if req.Action == "saveFolder" {
			folder = req.Folder
		}
		path, e := destination(folder, req.Action == "saveFolder")
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		rel, _ := filepath.Rel(downloadRoot, path)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"root": downloadRoot, "folder": filepath.ToSlash(rel), "locations": saved})
		return
	}
	var result any
	var e error
	if r.URL.Path == "/ui" && req.Action == "deleteFailed" {
		queueMu.Lock()
		result, e = deleteFailed(req.ID)
		queueMu.Unlock()
	} else {
		result, e = action(req.Action, req.ID, req.URL, req.Folder)
	}
	if e != nil {
		http.Error(w, e.Error(), 400)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func main() {
	if len(os.Args) > 1 && os.Args[0] == "/system/bin/linker64" {
		os.Args = os.Args[1:]
	}
	addr := flag.String("listen", "127.0.0.1:8080", "web address")
	dir := flag.String("dir", "downloads", "download directory")
	flag.Parse()
	root, e := filepath.Abs(*dir)
	if e != nil {
		log.Fatal(e)
	}
	if e = os.MkdirAll(root, 0755); e != nil {
		log.Fatal(e)
	}
	session := filepath.Join(root, ".aria2-session")
	file, e := os.OpenFile(session, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		log.Fatal(e)
	}
	lock, e := lockDirectory(file)
	if e != nil {
		log.Fatal("Download directory already in use")
	}
	defer lock.Close()
	if lock != file {
		file.Close()
	}
	downloadRoot = root
	if e = loadFailures(); e != nil {
		log.Fatal(e)
	}
	initAccess(root)
	web, e := net.Listen("tcp", *addr)
	if e != nil {
		log.Fatal(e)
	}
	sock, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		log.Fatal(e)
	}
	port := sock.Addr().(*net.TCPAddr).Port
	sock.Close()
	endpoint = fmt.Sprintf("http://127.0.0.1:%d/jsonrpc", port)
	key := make([]byte, 32)
	if _, e = rand.Read(key); e != nil {
		log.Fatal(e)
	}
	secret := hex.EncodeToString(key)
	token = "token:" + secret
	cmd := exec.Command("aria2c", "--no-conf", "--enable-rpc", "--rpc-listen-all=false", fmt.Sprintf("--rpc-listen-port=%d", port), "--rpc-secret="+secret, "--dir="+root, "--input-file="+session, "--save-session="+session, "--save-session-interval=10", "--follow-torrent=false", "--follow-metalink=false", "--enable-dht=false", "--enable-dht6=false", "--enable-peer-exchange=false", "--summary-interval=0", "--console-log-level=warn", "--file-allocation=none")
	// Android app sandboxes may require launching native executables via linker64.
	if prefix := os.Getenv("ARIA2_ANDROID_PREFIX"); prefix != "" {
		args := []string{filepath.Join(prefix, "bin/aria2c"), "--ca-certificate=" + filepath.Join(prefix, "etc/tls/cert.pem")}
		cmd = exec.Command("/system/bin/linker64", append(args, cmd.Args[1:]...)...)
		cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+filepath.Join(prefix, "lib"), "OPENSSL_MODULES="+filepath.Join(prefix, "lib/ossl-modules"))
	}
	if runtime.GOOS == "windows" {
		cmd.Args = append(cmd.Args, fmt.Sprintf("--stop-with-process=%d", os.Getpid()))
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	if e = cmd.Start(); e != nil {
		log.Fatal(e)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	server := http.Server{Handler: http.HandlerFunc(serve), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("aria2-web http://%s • %s", web.Addr(), root)
	go func() {
		if e := server.Serve(web); e != http.ErrServerClosed {
			log.Print(e)
			signals <- syscall.SIGTERM
		}
	}()
	select {
	case e := <-done:
		log.Fatalf("aria2 exited: %v", e)
	case <-signals:
		server.Close()
		if runtime.GOOS == "windows" {
			_, _ = rpc("shutdown")
		} else {
			cmd.Process.Signal(syscall.SIGTERM)
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			cmd.Process.Kill()
			<-done
		}
	}
}
