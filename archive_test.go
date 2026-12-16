package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func zipFixture(t *testing.T, names ...string) *zip.Reader {
	t.Helper()
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	for _, name := range names {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte("test contents")); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(data.Bytes()), int64(data.Len()))
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		t.Fatal(err)
	}
	return reader
}

func TestInspectZIPRejectsUnsafeEntries(t *testing.T) {
	for _, name := range []string{"../escape", "/absolute", "x/../../y", "C:/drive", "x\\escape", "nested/end."} {
		t.Run(name, func(t *testing.T) {
			if _, err := inspectZIP(zipFixture(t, name), "test.zip"); err == nil {
				t.Fatal("accepted unsafe entry")
			}
		})
	}
	reader := zipFixture(t, "link")
	reader.File[0].SetMode(os.ModeSymlink | 0777)
	if _, err := inspectZIP(reader, "test.zip"); err == nil {
		t.Fatal("accepted symlink")
	}
	reader = zipFixture(t, "large")
	reader.File[0].UncompressedSize64 = maxZIPBytes + 1
	if _, err := inspectZIP(reader, "test.zip"); err == nil {
		t.Fatal("accepted oversized archive")
	}
}

func TestExtractZIPCleanup(t *testing.T) {
	for _, tc := range []struct {
		name      string
		entries   []string
		cancel    bool
		wantError bool
	}{
		{name: "success", entries: []string{"nested/one.txt", "nested/two.txt"}},
		{name: "duplicate", entries: []string{"nested/one.txt", "nested/one.txt"}, wantError: true},
		{name: "cancelled", entries: []string{"nested/one.txt", "nested/two.txt"}, cancel: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			if err := root.Mkdir("output", 0755); err != nil {
				t.Fatal(err)
			}
			reader := zipFixture(t, tc.entries...)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			err = unpackZIP(ctx, root, "output", reader, func(int) {
				if tc.cancel {
					cancel()
				}
			})
			if tc.wantError {
				if err == nil {
					t.Fatal("expected extraction to fail")
				}
				if _, err := root.Stat("output"); !os.IsNotExist(err) {
					t.Fatalf("output still exists: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "output", "nested", "one.txt"))
			if err != nil || string(data) != "test contents" {
				t.Fatalf("unexpected output %q: %v", data, err)
			}
		})
	}
}
