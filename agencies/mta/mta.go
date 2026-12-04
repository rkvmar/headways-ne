package mta

import (
	"context"
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	gtfs "github.com/MobilityData/gtfs-realtime-bindings/golang/gtfs"

	"headways-server-template/server"
)

const (
	subwayID   = "MTA"
	subwayName = "MTA New York City Transit"
	lirrID     = "LIRR"
	lirrName   = "Long Island Rail Road"
	mnrID      = "MNR"
	mnrName    = "Metro-North Railroad"
)

func init() {
	server.Register(newSubway())
	server.Register(newLIRR())
	server.Register(newMNR())
	server.Register(newBus())
}

type Agency struct {
	id           string
	name         string
	shortName    string
	gtfsURL      string
	dir          string
	feedURLs     []string
	pollInterval time.Duration
}

func newSubway() *Agency {
	return &Agency{
		id:           subwayID,
		name:         subwayName,
		shortName:    subwayID,
		gtfsURL:      "https://rrgtfsfeeds.s3.amazonaws.com/gtfs_supplemented.zip",
		dir:          filepath.Join("data", "mta", "gtfs"),
		pollInterval: 20 * time.Second,
		feedURLs: []string{
			"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs",
			"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-ace",
			"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-bdfm",
			"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-g",
			"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-jz",
			"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-l",
			"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-nqrw",
			"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-si",
		},
	}
}

func newLIRR() *Agency {
	return &Agency{
		id:           lirrID,
		name:         lirrName,
		shortName:    "LIRR",
		gtfsURL:      "https://rrgtfsfeeds.s3.amazonaws.com/gtfslirr.zip",
		dir:          filepath.Join("data", "lirr", "gtfs"),
		pollInterval: 30 * time.Second,
		feedURLs: []string{
			"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/lirr%2Fgtfs-lirr",
		},
	}
}

func newMNR() *Agency {
	return &Agency{
		id:           mnrID,
		name:         mnrName,
		shortName:    "Metro-North",
		gtfsURL:      "https://rrgtfsfeeds.s3.amazonaws.com/gtfsmnr.zip",
		dir:          filepath.Join("data", "mnr", "gtfs"),
		pollInterval: 30 * time.Second,
		feedURLs: []string{
			"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/mnr%2Fgtfs-mnr",
		},
	}
}

func (a *Agency) ID() string                  { return a.id }
func (a *Agency) Name() string                { return a.name }
func (a *Agency) ShortName() string           { return a.shortName }
func (a *Agency) PollInterval() time.Duration { return a.pollInterval }

// matchTrip maps a realtime trip to the static feed. Metro-North realtime trip
// update ids are unrelated to the static feed, so those are matched by route,
// start time and stop sequence. Its vehicle entities carry the train number,
// which is the static trip's short name.
func (a *Agency) matchTrip(g *server.GTFS, desc *gtfs.TripDescriptor, date string, stops []string) string {
	if a.id != mnrID {
		return g.MatchTrip(desc.GetTripId(), date)
	}
	active := g.ServicesOn(date)
	for id, trip := range g.Trips {
		if trip.ShortName == desc.GetTripId() && active[trip.ServiceID] {
			return id
		}
	}
	if desc.GetStartTime() == "" || len(stops) == 0 {
		return ""
	}
	for id, trip := range g.Trips {
		if !active[trip.ServiceID] || trip.RouteID != desc.GetRouteId() {
			continue
		}
		schedule := g.StopTimes[id]
		if len(schedule) == 0 {
			continue
		}
		first := schedule[0].Departure
		if first < 0 {
			first = schedule[0].Arrival
		}
		if server.GTFSSeconds(first) == desc.GetStartTime() && stopsMatch(schedule, stops) {
			return id
		}
	}
	return ""
}

func stopsMatch(schedule []server.StopTime, stops []string) bool {
	j := 0
	for _, st := range schedule {
		if j < len(stops) && st.StopID == stops[j] {
			j++
		}
	}
	return j == len(stops)
}

var staticMu sync.Mutex

func (a *Agency) LoadStatic(ctx context.Context) (*server.GTFS, error) {
	staticMu.Lock()
	defer staticMu.Unlock()

	load := func() error { return ensureStatic(ctx, a.dir, a.gtfsURL) }
	if a.id == busID {
		load = func() error { return ensureBusStatic(ctx, a.dir) }
	}
	if err := load(); err != nil {
		if _, statErr := os.Stat(filepath.Join(a.dir, "trips.txt")); statErr != nil {
			return nil, err
		}
		log.Printf("%s: using cached GTFS: %v", a.id, err)
	}
	g, err := server.LoadGTFS(a.dir)
	if err != nil {
		return nil, err
	}
	if a.id == busID {
		styleBusRoutes(g)
	} else if a.id == mnrID {
		trimShapes(g)
	}
	return g, nil
}

// MNR reuses one full-line shape per direction, so short-turn trips draw a
// line past their last stop. Trim each trip's shape to its own endpoints.
func trimShapes(g *server.GTFS) {
	type key struct{ shape, from, to string }
	cache := map[key]string{}
	for _, trip := range g.Trips {
		schedule := g.StopTimes[trip.ID]
		pts := g.Shapes[trip.ShapeID]
		if len(schedule) < 2 || len(pts) < 2 {
			continue
		}
		fromStop := g.Stops[schedule[0].StopID]
		toStop := g.Stops[schedule[len(schedule)-1].StopID]
		if fromStop == nil || toStop == nil {
			continue
		}
		from := nearestPoint(pts, fromStop.Lat, fromStop.Lon)
		to := nearestPoint(pts, toStop.Lat, toStop.Lon)
		if from == to {
			continue
		}
		k := key{trip.ShapeID, schedule[0].StopID, schedule[len(schedule)-1].StopID}
		id, ok := cache[k]
		if !ok {
			lo, hi := from, to
			reverse := false
			if lo > hi {
				lo, hi = hi, lo
				reverse = true
			}
			seg := make([]server.ShapePoint, 0, hi-lo+1)
			seg = append(seg, pts[lo:hi+1]...)
			if reverse {
				for i, j := 0, len(seg)-1; i < j; i, j = i+1, j-1 {
					seg[i], seg[j] = seg[j], seg[i]
				}
			}
			id = "mnr:" + trip.ShapeID + ":" + k.from + ":" + k.to
			g.Shapes[id] = seg
			cache[k] = id
		}
		trip.ShapeID = id
	}
}

func nearestPoint(pts []server.ShapePoint, lat, lon float64) int {
	best, bestDist := 0, math.MaxFloat64
	cos := math.Cos(lat * math.Pi / 180)
	for i, p := range pts {
		dlat := p.Lat - lat
		dlon := (p.Lon - lon) * cos
		if d := dlat*dlat + dlon*dlon; d < bestDist {
			best, bestDist = i, d
		}
	}
	return best
}

func ensureStatic(ctx context.Context, dir, url string) error {
	trips := filepath.Join(dir, "trips.txt")
	if info, err := os.Stat(trips); err == nil && time.Since(info.ModTime()) < 24*time.Hour {
		return nil
	}
	if err := downloadAndUnzip(ctx, url, dir); err != nil {
		return err
	}
	now := time.Now()
	os.Chtimes(trips, now, now)
	return nil
}
