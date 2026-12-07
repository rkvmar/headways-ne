package mta

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var httpClient = &http.Client{Timeout: 60 * time.Second}

// Static GTFS archives are tens of MB and the bus feed downloads six of them;
// the realtime timeout is too short for that on a slow host.
var staticClient = &http.Client{Timeout: 10 * time.Minute}

func get(ctx context.Context, url string) ([]byte, error) {
	return fetch(ctx, httpClient, url)
}

func getStatic(ctx context.Context, url string) ([]byte, error) {
	return fetch(ctx, staticClient, url)
}

func fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; headways-template)")
	req.Header.Set("Accept", "*/*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", strings.Split(url, "?")[0], resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func downloadAndUnzip(ctx context.Context, url, dir string) error {
	data, err := getStatic(ctx, url)
	if err != nil {
		return err
	}
	zipPath := filepath.Join(filepath.Dir(dir), "gtfs.zip")
	if err := os.MkdirAll(filepath.Dir(zipPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(zipPath, data, 0o644); err != nil {
		return err
	}
	return unzip(zipPath, dir)
}

func unzip(path, dir string) error {
	r, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer r.Close()

	tmp := dir + ".tmp"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for _, f := range r.File {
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
