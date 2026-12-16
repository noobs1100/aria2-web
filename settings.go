package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type preferences struct {
	Speed      int               `json:"speed"`
	Concurrent int               `json:"concurrent"`
	Categories map[string]string `json:"categories"`
}
type request struct {
	Action, ID, URL, Folder, Filename string
	Speed                             int
	Settings                          preferences
}

var settings = preferences{Concurrent: 5, Categories: map[string]string{}}
var configRoot string

func configFile(name string) string {
	if configRoot == "" {
		return filepath.Join(downloadRoot, name)
	}
	return filepath.Join(configRoot, name)
}

func setupConfig(dir string) error {
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(base, "aria2-web", fmt.Sprintf("%.16x", sha256.Sum256([]byte(downloadRoot))))
	}
	var err error
	configRoot, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(configRoot, 0700); err != nil {
		return err
	}
	for _, name := range []string{".aria2-session", ".aria2-web-folder", ".aria2-web-keys", ".aria2-web-locations", ".aria2-web-failed"} {
		old := filepath.Join(downloadRoot, name)
		dest := configFile(name)
		if _, e := os.Lstat(dest); !os.IsNotExist(e) {
			continue
		}
		info, e := os.Lstat(old)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("invalid legacy file %s", old)
		}
		data, e := os.ReadFile(old)
		if e != nil {
			return e
		}
		if e = saveSetting(dest, data); e != nil {
			return e
		}
		if e = os.Remove(old); e != nil {
			return e
		}
	}
	data, err := os.ReadFile(configFile("settings.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &settings)
}

func rate(n int) (string, error) {
	if n < 0 || n > 100000000 {
		return "", errors.New("Use 0 to 100000000 KiB/s")
	}
	return strconv.FormatInt(int64(n)*1024, 10), nil
}

func configure(p preferences) (any, error) {
	limit, e := rate(p.Speed)
	if e != nil {
		return nil, e
	}
	if p.Concurrent < 1 || p.Concurrent > 100 {
		return nil, errors.New("Choose 1 to 100 simultaneous downloads")
	}
	for ext, dir := range p.Categories {
		if ext == "" || strings.ContainsAny(ext, ". /\\,") || dir == "" {
			return nil, errors.New("Provide an extension and folder for each rule")
		}
		if _, e = destination(dir, false); e != nil {
			return nil, e
		}
	}
	opts := map[string]string{"max-overall-download-limit": limit, "max-concurrent-downloads": strconv.Itoa(p.Concurrent)}
	if _, e = rpc("changeGlobalOption", opts); e != nil {
		return nil, e
	}
	data, _ := json.Marshal(p)
	if e = saveSetting(configFile("settings.json"), data); e != nil {
		return nil, e
	}
	settings = p
	return settings, nil
}

func addWithOptions(raw, folder, name string, speed int) (json.RawMessage, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.HasSuffix(strings.ToLower(strings.TrimRight(u.Path, "/ ")), ".torrent") {
		return nil, errors.New("Enter a direct HTTP or HTTPS file URL. Torrents are disabled.")
	}
	limit, err := rate(speed)
	if err != nil {
		return nil, err
	}
	opts := map[string]string{"max-download-limit": limit}
	source := u.Path
	if name != "" {
		if strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\:\r\n\x00") || !filepath.IsLocal(name) || strings.TrimRight(name, ". ") != name || strings.EqualFold(filepath.Ext(name), ".torrent") {
			return nil, errors.New("Choose a plain filename without a path")
		}
		opts["out"] = name
		source = name
	}
	if folder == "" {
		folder = settings.Categories[strings.TrimPrefix(strings.ToLower(filepath.Ext(source)), ".")]
	}
	dir, err := destination(folder, false)
	if err != nil {
		return nil, err
	}
	opts["dir"] = dir
	return rpc("addUri", []string{u.String()}, opts)
}
