package amtrak

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var httpClient = &http.Client{Timeout: 120 * time.Second}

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

func downloadAndUnzip(ctx context.Context, url, dir string) error {
	data, err := get(ctx, url)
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

// filterGTFS keeps only Acela and Northeast Regional, so the agency does not
// advertise every Amtrak route in the client.
func filterGTFS(dir string) error {
	keepRoutes := map[string]bool{"88": true, "40751": true}
	if err := filterRows(filepath.Join(dir, "routes.txt"), func(rec []string, col map[string]int) bool {
		return keepRoutes[field(rec, col, "route_id")]
	}); err != nil {
		return err
	}
	keepTrips := map[string]bool{}
	if err := filterRows(filepath.Join(dir, "trips.txt"), func(rec []string, col map[string]int) bool {
		if !keepRoutes[field(rec, col, "route_id")] {
			return false
		}
		keepTrips[field(rec, col, "trip_id")] = true
		return true
	}); err != nil {
		return err
	}
	return filterRows(filepath.Join(dir, "stop_times.txt"), func(rec []string, col map[string]int) bool {
		return keepTrips[field(rec, col, "trip_id")]
	})
}

func filterRows(path string, keep func(rec []string, col map[string]int) bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil {
		f.Close()
		return err
	}
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\ufeff")
	}
	col := make(map[string]int, len(header))
	for i, h := range header {
		col[h] = i
	}
	rows := [][]string{header}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		if keep(rec, col) {
			rows = append(rows, rec)
		}
	}
	f.Close()

	tmp := path + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := csv.NewWriter(out)
	w.WriteAll(rows)
	w.Flush()
	writeErr := w.Error()
	closeErr := out.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, path)
}

func field(rec []string, col map[string]int, name string) string {
	if i, ok := col[name]; ok && i < len(rec) {
		return rec[i]
	}
	return ""
}
