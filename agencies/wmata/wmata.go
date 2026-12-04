package wmata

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
	agencyID   = "WMATA"
	agencyName = "Washington Metropolitan Area Transit Authority"
	gtfsURL    = "https://api.wmata.com/gtfs/rail-bus-gtfs-static.zip"
)

func init() { server.Register(New()) }

type Agency struct{}

func New() *Agency { return &Agency{} }

func (a *Agency) ID() string                  { return agencyID }
func (a *Agency) Name() string                { return agencyName }
func (a *Agency) ShortName() string           { return "WMATA" }
func (a *Agency) PollInterval() time.Duration { return 20 * time.Second }

var staticMu sync.Mutex

func (a *Agency) LoadStatic(ctx context.Context) (*server.GTFS, error) {
	staticMu.Lock()
	defer staticMu.Unlock()

	dir := filepath.Join("data", "wmata", "gtfs")
	if err := ensureStatic(ctx, dir); err != nil {
		if _, statErr := os.Stat(filepath.Join(dir, "trips.txt")); statErr != nil {
			return nil, err
		}
		log.Printf("%s: using cached GTFS: %v", agencyID, err)
	}
	return server.LoadGTFS(dir)
}

func ensureStatic(ctx context.Context, dir string) error {
	trips := filepath.Join(dir, "trips.txt")
	if info, err := os.Stat(trips); err == nil && time.Since(info.ModTime()) < 24*time.Hour {
		return nil
	}
	if err := downloadAndUnzip(ctx, gtfsURL, dir); err != nil {
		return err
	}
	now := time.Now()
	os.Chtimes(trips, now, now)
	return nil
}
