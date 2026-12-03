package septa

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const gtfsURL = "https://github.com/septadev/GTFS/releases/latest/download/gtfs_public.zip"

var httpClient = &http.Client{Timeout: 60 * time.Second}

var (
	staticMu      sync.Mutex
	staticTargets = []struct {
		archive string
		dir     string
	}{
		{"google_bus.zip", filepath.Join("data", "septa-bus", "gtfs")},
		{"google_rail.zip", filepath.Join("data", "septa-rail", "gtfs")},
	}
)

func get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; headways-template)")
	req.Header.Set("Accept", "*/*")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// ensureStatic downloads the public archive once and extracts both the bus and rail feeds.
func ensureStatic(ctx context.Context) error {
	staticMu.Lock()
	defer staticMu.Unlock()

	stale := false
	for _, t := range staticTargets {
		info, err := os.Stat(filepath.Join(t.dir, "trips.txt"))
		if err != nil || time.Since(info.ModTime()) >= 24*time.Hour {
			stale = true
			break
		}
	}
	if !stale {
		return nil
	}

	data, err := get(ctx, gtfsURL)
	if err != nil {
		return err
	}
	for _, t := range staticTargets {
		if err := extractNested(data, t.archive, t.dir); err != nil {
			return err
		}
		now := time.Now()
		os.Chtimes(filepath.Join(t.dir, "trips.txt"), now, now)
	}
	return nil
}

func extractNested(data []byte, name, dir string) error {
	outer, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	var src *zip.File
	for _, f := range outer.File {
		if f.Name == name {
			src = f
			break
		}
	}
	if src == nil {
		return fmt.Errorf("%s: %s not found", gtfsURL, name)
	}
	rc, err := src.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	nested, err := io.ReadAll(rc)
	if err != nil {
		return err
	}
	inner, err := zip.NewReader(bytes.NewReader(nested), int64(len(nested)))
	if err != nil {
		return err
	}

	tmp := dir + ".tmp"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for _, f := range inner.File {
		if f.FileInfo().IsDir() || !strings.HasSuffix(f.Name, ".txt") {
			continue
		}
		name := filepath.Base(f.Name)
		if name != f.Name {
			continue
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		dst, err := os.Create(filepath.Join(tmp, name))
		if err != nil {
			src.Close()
			return err
		}
		_, err = io.Copy(dst, src)
		src.Close()
		dst.Close()
		if err != nil {
			return err
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}
