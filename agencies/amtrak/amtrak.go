package amtrak

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"headways-server-template/server"
)

const (
	agencyID   = "AMTRAK"
	agencyName = "Amtrak"
	gtfsURL    = "https://content.amtrak.com/content/gtfs/GTFS.zip"
)

func init() { server.Register(New()) }

type Agency struct{}

func New() *Agency { return &Agency{} }

func (a *Agency) ID() string                  { return agencyID }
func (a *Agency) Name() string                { return agencyName }
func (a *Agency) ShortName() string           { return "Amtrak" }
func (a *Agency) PollInterval() time.Duration { return 30 * time.Second }

var staticMu sync.Mutex

func (a *Agency) LoadStatic(ctx context.Context) (*server.GTFS, error) {
	staticMu.Lock()
	defer staticMu.Unlock()

	dir := filepath.Join("data", "amtrak", "gtfs")
	if err := ensureStatic(ctx, dir); err != nil {
		if _, statErr := os.Stat(filepath.Join(dir, "trips.txt")); statErr != nil {
			return nil, err
		}
		log.Printf("%s: using cached GTFS: %v", agencyID, err)
	}
	g, err := server.LoadGTFS(dir)
	if err != nil {
		return nil, err
	}
	for id, short := range map[string]string{"88": "NER", "40751": "Acela"} {
		if r, ok := g.Routes[id]; ok {
			r.ShortName = short
			g.Routes[id] = r
		}
	}
	return g, nil
}

func ensureStatic(ctx context.Context, dir string) error {
	trips := filepath.Join(dir, "trips.txt")
	if info, err := os.Stat(trips); err == nil && time.Since(info.ModTime()) < 24*time.Hour {
		return nil
	}
	if err := downloadAndUnzip(ctx, gtfsURL, dir); err != nil {
		return err
	}
	if err := filterGTFS(dir); err != nil {
		return err
	}
	now := time.Now()
	os.Chtimes(trips, now, now)
	return nil
}
