package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxZIPBytes = 256 << 30
const maxZIPEntries = 100000

type zipSummary struct {
	Folder string   `json:"folder"`
	Names  []string `json:"names"`
	Count  int      `json:"count"`
	Bytes  uint64   `json:"bytes"`
}

type extractionStatus struct {
	State   string `json:"state"`
	Folder  string `json:"folder"`
	Written uint64 `json:"written"`
	Total   uint64 `json:"total"`
	Error   string `json:"error,omitempty"`
}

type extractionRecord struct {
	extractionStatus
	Source   string
	Size     int64
	Modified time.Time
}

var extracted = map[string]extractionRecord{}

func saveExtractions() error {
	data, err := json.Marshal(extracted)
	if err != nil {
		return err
	}
	return saveSetting(configFile(".aria2-web-extracted"), data)
}

func loadExtractions() error {
	data, err := os.ReadFile(configFile(".aria2-web-extracted"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &extracted)
}

func deleteExtractedZIP(id string) error {
	record, ok := extracted[id]
	if !ok || (extraction.id == id && extraction.cancel != nil) {
		return errors.New("Finish extracting the ZIP before deleting it")
	}
	root, err := os.OpenRoot(downloadRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	dest, err := root.Lstat(filepath.FromSlash(record.Folder))
	if err != nil || !dest.IsDir() {
		return errors.New("The extracted folder is missing")
	}
	info, err := root.Lstat(record.Source)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != record.Size || !info.ModTime().Equal(record.Modified) {
		return errors.New("The original ZIP has changed")
	}
	if _, err := root.Lstat(record.Source + ".aria2"); !os.IsNotExist(err) {
		return errors.New("The ZIP may be in use by a download")
	}
	return root.Remove(record.Source)
}

var extraction struct {
	sync.Mutex
	id     string
	status extractionStatus
	cancel context.CancelFunc
}

func archiveAction(req request) (any, error) {
	extraction.Lock()
	defer extraction.Unlock()
	switch req.Action {
	case "deleteZIP":
		return true, deleteExtractedZIP(req.ID)
	case "extractStatus", "cancelExtract":
		if extraction.id != req.ID || req.ID == "" {
			if record, ok := extracted[req.ID]; ok {
				return record.extractionStatus, nil
			}
			return extractionStatus{State: "idle"}, nil
		}
		if req.Action == "cancelExtract" && extraction.status.State == "running" {
			extraction.status.State = "cancelling"
			extraction.cancel()
		}
		return extraction.status, nil
	case "extract":
		if extraction.cancel != nil {
			return nil, errors.New("An extraction is already in progress")
		}
	}

	root, file, reader, source, err := openDownloadZIP(req.ID)
	if err != nil {
		return nil, err
	}
	keepOpen := false
	defer func() {
		if !keepOpen {
			file.Close()
			root.Close()
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	summary, err := inspectZIP(reader, source)
	if err != nil {
		return nil, err
	}
	if req.Action == "inspectZIP" {
		return summary, nil
	}

	folder := strings.TrimSpace(req.Folder)
	if folder == "" {
		folder = summary.Folder
	}
	if !validZIPPath(folder) {
		return nil, errors.New("Enter a new folder relative to the download root")
	}
	folder = filepath.FromSlash(folder)
	parent := filepath.Dir(folder)
	for dir := parent; dir != "."; dir = filepath.Dir(dir) {
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return nil, errors.New("The parent folder must already exist and cannot be a symbolic link")
		}
	}
	dest, err := root.OpenRoot(parent)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(folder)
	if err = dest.Mkdir(name, 0755); err != nil {
		dest.Close()
		if os.IsExist(err) {
			return nil, errors.New("That folder already exists. Choose a new folder name")
		}
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	extraction.id = req.ID
	extraction.status = extractionStatus{State: "running", Folder: filepath.ToSlash(folder), Total: summary.Bytes}
	extraction.cancel = cancel
	keepOpen = true
	go func() {
		defer cancel()
		defer root.Close()
		defer file.Close()
		defer dest.Close()
		err := unpackZIP(ctx, dest, name, reader, func(n int) {
			extraction.Lock()
			extraction.status.Written += uint64(n)
			extraction.Unlock()
		})
		extraction.Lock()
		defer extraction.Unlock()
		extraction.cancel = nil
		switch {
		case errors.Is(err, context.Canceled):
			extraction.status.State = "cancelled"
		case err != nil:
			extraction.status.State = "error"
			extraction.status.Error = err.Error()
		default:
			extraction.status.State = "complete"
			prior, hadPrior := extracted[req.ID]
			extracted[req.ID] = extractionRecord{extraction.status, source, info.Size(), info.ModTime()}
			if err := saveExtractions(); err != nil {
				if hadPrior {
					extracted[req.ID] = prior
				} else {
					delete(extracted, req.ID)
				}
				extraction.status.State = "error"
				extraction.status.Error = "Files extracted, but saving the status failed: " + err.Error()
			}
		}
	}()
	return extraction.status, nil
}

func openDownloadZIP(id string) (*os.Root, *os.File, *zip.Reader, string, error) {
	raw, err := resultStatus(id)
	if err != nil {
		return nil, nil, nil, "", err
	}
	var job cleanupJob
	if json.Unmarshal(raw, &job) != nil || job.Status != "complete" || len(job.Files) != 1 {
		return nil, nil, nil, "", errors.New("Select a completed ZIP download")
	}
	name := job.Files[0].Path
	rel, err := filepath.Rel(downloadRoot, name)
	if err != nil || !filepath.IsLocal(rel) || !strings.EqualFold(filepath.Ext(rel), ".zip") {
		return nil, nil, nil, "", errors.New("Select a completed ZIP download within the download folder")
	}
	root, err := os.OpenRoot(downloadRoot)
	if err != nil {
		return nil, nil, nil, "", err
	}
	file, reader, err := readZIP(root, rel)
	if err != nil {
		root.Close()
	}
	return root, file, reader, rel, err
}

func readZIP(root *os.Root, name string) (*os.File, *zip.Reader, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("ZIP must be a regular file")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	reader, err := zip.NewReader(file, info.Size())
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return file, reader, nil
}

func validZIPPath(name string) bool {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if !filepath.IsLocal(part) || strings.TrimRight(part, " .") != part {
			return false
		}
	}
	return true
}

func inspectZIP(reader *zip.Reader, source string) (zipSummary, error) {
	folder := strings.TrimSuffix(source, filepath.Ext(source))
	if !validZIPPath(filepath.ToSlash(folder)) || filepath.Base(source) == filepath.Ext(source) {
		folder = filepath.Join(filepath.Dir(source), "extracted")
	}
	result := zipSummary{Folder: filepath.ToSlash(folder), Names: []string{}, Count: len(reader.File)}
	if result.Count == 0 || result.Count > maxZIPEntries {
		return result, errors.New("ZIP must contain between 1 and 100,000 entries")
	}
	for _, entry := range reader.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if !validZIPPath(name) || (!entry.Mode().IsRegular() && !entry.Mode().IsDir()) {
			return result, fmt.Errorf("Unsafe ZIP entry %q", entry.Name)
		}
		if entry.Flags&1 != 0 || (entry.Method != zip.Store && entry.Method != zip.Deflate) {
			return result, errors.New("Encrypted ZIPs and unsupported compression methods cannot be extracted")
		}
		if entry.UncompressedSize64 > maxZIPBytes-result.Bytes {
			return result, errors.New("ZIP exceeds the 256 GiB extraction limit")
		}
		result.Bytes += entry.UncompressedSize64
		if len(result.Names) < 100 {
			result.Names = append(result.Names, entry.Name)
		}
	}
	return result, nil
}

func unpackZIP(ctx context.Context, root *os.Root, folder string, reader *zip.Reader, progress func(int)) (err error) {
	created := []string{folder}
	dirs := map[string]bool{folder: true}
	defer func() {
		if err == nil {
			return
		}
		var cleanupErr error
		for i := len(created) - 1; i >= 0; i-- {
			if removeErr := root.Remove(created[i]); removeErr != nil && !os.IsNotExist(removeErr) && cleanupErr == nil {
				cleanupErr = removeErr
			}
		}
		if cleanupErr != nil {
			err = fmt.Errorf("Extraction stopped and some output could not be cleaned up: %v", err)
		}
	}()
	for _, entry := range reader.File {
		if err = ctx.Err(); err != nil {
			return err
		}
		name := filepath.Join(folder, filepath.FromSlash(strings.TrimSuffix(entry.Name, "/")))
		dir := filepath.Dir(name)
		if entry.Mode().IsDir() {
			dir = name
		}
		var missing []string
		for !dirs[dir] {
			missing = append(missing, dir)
			dir = filepath.Dir(dir)
		}
		for i := len(missing) - 1; i >= 0; i-- {
			path := missing[i]
			if err = root.Mkdir(path, 0755); err != nil {
				return err
			}
			dirs[path] = true
			created = append(created, path)
		}
		if entry.Mode().IsDir() {
			continue
		}
		out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		created = append(created, name)
		err = copyZIPEntry(ctx, out, entry, progress)
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return ctx.Err()
}

type zipOutput struct {
	ctx      context.Context
	out      io.Writer
	progress func(int)
}

func (w zipOutput) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := w.out.Write(p)
	w.progress(n)
	return n, err
}

func copyZIPEntry(ctx context.Context, out io.Writer, entry *zip.File, progress func(int)) error {
	in, err := entry.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	size := int64(entry.UncompressedSize64)
	n, err := io.Copy(zipOutput{ctx, out, progress}, io.LimitReader(in, size+1))
	if err == nil && n != size {
		return errors.New("ZIP entry size does not match the archive")
	}
	return err
}

func withExtractionStatus(results []json.RawMessage) []json.RawMessage {
	extraction.Lock()
	defer extraction.Unlock()
	for i, raw := range results {
		record, ok := extracted[completedZIP(raw)]
		if !ok {
			continue
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			continue
		}
		fields["extractedTo"], _ = json.Marshal(record.Folder)
		_, err := os.Lstat(filepath.Join(downloadRoot, record.Source))
		fields["zipDeleted"], _ = json.Marshal(os.IsNotExist(err))
		results[i], _ = json.Marshal(fields)
	}
	return results
}
