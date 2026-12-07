package mta

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"headways-server-template/server"
)

const (
	busID   = "MTA_BUS"
	busName = "MTA New York City Bus"
)

// The bus GTFS is split by borough; the six files are merged into one dataset.
var busGTFSURLs = []string{
	"https://rrgtfsfeeds.s3.amazonaws.com/gtfs_bx.zip",
	"https://rrgtfsfeeds.s3.amazonaws.com/gtfs_b.zip",
	"https://rrgtfsfeeds.s3.amazonaws.com/gtfs_m.zip",
	"https://rrgtfsfeeds.s3.amazonaws.com/gtfs_q.zip",
	"https://rrgtfsfeeds.s3.amazonaws.com/gtfs_si.zip",
	"https://rrgtfsfeeds.s3.amazonaws.com/gtfs_busco.zip",
}

// Bus GTFS names Select Bus Service routes "B44-SBS"; display them as "B44+".
func styleBusRoutes(g *server.GTFS) {
	for id, r := range g.Routes {
		name := strings.TrimSpace(r.ShortName)
		if !strings.HasSuffix(strings.ToUpper(name), "SBS") {
			continue
		}
		r.ShortName = strings.TrimRight(name[:len(name)-3], "- ") + "+"
		r.Color = "00A8D6"
		g.Routes[id] = r
	}
}

func newBus() *Agency {
	query := ""
	if key := os.Getenv("MTA_BUS_API_KEY"); key != "" {
		query = "?key=" + url.QueryEscape(key)
	}
	return &Agency{
		id:           busID,
		name:         busName,
		shortName:    "MTA Bus",
		dir:          filepath.Join("data", "mta-bus", "gtfs"),
		pollInterval: 30 * time.Second,
		feedURLs: []string{
			"https://gtfsrt.prod.obanyc.com/tripUpdates" + query,
			"https://gtfsrt.prod.obanyc.com/vehiclePositions" + query,
		},
	}
}

type mergeSpec struct {
	name string
	keys []string
}

var busMergeSpecs = []mergeSpec{
	{"agency.txt", []string{"agency_id"}},
	{"routes.txt", []string{"route_id"}},
	{"stops.txt", []string{"stop_id"}},
	{"trips.txt", []string{"trip_id"}},
	{"stop_times.txt", nil},
	{"shapes.txt", nil},
	{"calendar.txt", []string{"service_id"}},
	{"calendar_dates.txt", []string{"service_id", "date"}},
}

type mergeTable struct {
	file *os.File
	wr   *csv.Writer
	seen map[string]bool
}

func ensureBusStatic(ctx context.Context, dir string) error {
	trips := filepath.Join(dir, "trips.txt")
	if info, err := os.Stat(trips); err == nil && time.Since(info.ModTime()) < 24*time.Hour {
		return nil
	}

	tmp := dir + ".tmp"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}

	tables := map[string]*mergeTable{}
	closeAll := func() error {
		var first error
		for _, t := range tables {
			t.wr.Flush()
			if err := t.wr.Error(); err != nil && first == nil {
				first = err
			}
			if err := t.file.Close(); err != nil && first == nil {
				first = err
			}
		}
		return first
	}
	for _, u := range busGTFSURLs {
		data, err := getStatic(ctx, u)
		if err != nil {
			closeAll()
			return err
		}
		if err := mergeZip(data, tmp, tables); err != nil {
			closeAll()
			return err
		}
	}
	if err := closeAll(); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}

func mergeZip(data []byte, dir string, tables map[string]*mergeTable) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	for _, spec := range busMergeSpecs {
		zf := files[spec.name]
		if zf == nil {
			continue
		}
		if err := mergeTableFile(zf, filepath.Join(dir, spec.name), spec, tables); err != nil {
			return err
		}
	}
	return nil
}

func mergeTableFile(zf *zip.File, path string, spec mergeSpec, tables map[string]*mergeTable) error {
	rc, err := zf.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	r := csv.NewReader(rc)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil {
		return err
	}
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\ufeff")
	}

	t := tables[spec.name]
	if t == nil {
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		t = &mergeTable{file: f, wr: csv.NewWriter(f), seen: map[string]bool{}}
		if err := t.wr.Write(header); err != nil {
			f.Close()
			return err
		}
		tables[spec.name] = t
	}

	col := make(map[string]int, len(header))
	for i, h := range header {
		col[h] = i
	}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			continue
		}
		if len(spec.keys) > 0 {
			key := mergeKey(rec, col, spec.keys)
			if t.seen[key] {
				continue
			}
			t.seen[key] = true
		}
		if err := t.wr.Write(rec); err != nil {
			return err
		}
	}
}

func mergeKey(rec []string, col map[string]int, keys []string) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		if j, ok := col[k]; ok && j < len(rec) {
			parts[i] = rec[j]
		}
	}
	return strings.Join(parts, "\x00")
}
