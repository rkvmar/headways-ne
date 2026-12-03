package septa

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"headways-server-template/server"
)

const (
	busID    = "SEPTA"
	busName  = "SEPTA"
	railID   = "SEPTA_RAIL"
	railName = "SEPTA Regional Rail"
)

func init() {
	server.Register(newBus())
	server.Register(newRail())
}

type Agency struct {
	id        string
	name      string
	shortName string
	archive   string
	dir       string
	feedURLs  []string
}

func newBus() *Agency {
	return &Agency{
		id:        busID,
		name:      busName,
		shortName: "SEPTA",
		archive:   "google_bus.zip",
		dir:       filepath.Join("data", "septa-bus", "gtfs"),
		feedURLs: []string{
			"https://www3.septa.org/gtfsrt/septa-pa-us/Vehicle/rtVehiclePosition.pb",
			"https://www3.septa.org/gtfsrt/septa-pa-us/Trip/rtTripUpdates.pb",
		},
	}
}

func newRail() *Agency {
	return &Agency{
		id:        railID,
		name:      railName,
		shortName: "SEPTA Rail",
		archive:   "google_rail.zip",
		dir:       filepath.Join("data", "septa-rail", "gtfs"),
		feedURLs: []string{
			"https://www3.septa.org/gtfsrt/septarail-pa-us/Vehicle/rtVehiclePosition.pb",
			"https://www3.septa.org/gtfsrt/septarail-pa-us/Trip/rtTripUpdates.pb",
		},
	}
}

func (a *Agency) ID() string                  { return a.id }
func (a *Agency) Name() string                { return a.name }
func (a *Agency) ShortName() string           { return a.shortName }
func (a *Agency) PollInterval() time.Duration { return 20 * time.Second }

func (a *Agency) LoadStatic(ctx context.Context) (*server.GTFS, error) {
	if err := ensureStatic(ctx); err != nil {
		if _, statErr := os.Stat(filepath.Join(a.dir, "trips.txt")); statErr != nil {
			return nil, err
		}
		log.Printf("%s: using cached GTFS: %v", a.id, err)
	}
	return server.LoadGTFS(a.dir)
}
