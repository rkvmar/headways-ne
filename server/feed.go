package server

import (
	"sort"
	"sync"
	"time"
)

type Vehicle struct {
	EntityID            string
	VehicleID           string
	TripID              string
	RouteID             string
	RouteShortName      string
	DirectionID         int
	Delay               int
	Headsign            string
	ServiceID           string
	ShapeID             string
	BlockID             string
	TripShortName       string
	StartTime           string
	StartDate           string
	Lat                 float64
	Lon                 float64
	Bearing             *float64
	Speed               *float64
	Timestamp           int64
	StopID              string
	StopName            string
	CurrentStopSequence int
	Occupancy           string
}

type Prediction struct {
	StopID    string
	Sequence  int
	Arrival   int64
	Departure int64
}

type Feed struct {
	mu          sync.RWMutex
	vehicles    []*Vehicle
	predictions map[string]map[string]Prediction
	fetchedAt   time.Time
}

func NewFeed() *Feed {
	return &Feed{predictions: map[string]map[string]Prediction{}}
}

func (f *Feed) Set(vehicles []*Vehicle, predictions map[string]map[string]Prediction, at time.Time) {
	f.mu.Lock()
	f.vehicles = vehicles
	f.predictions = predictions
	f.fetchedAt = at
	f.mu.Unlock()
}

func (f *Feed) Snapshot() ([]*Vehicle, map[string]map[string]Prediction, time.Time) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.vehicles, f.predictions, f.fetchedAt
}

func (f *Feed) Prediction(tripID, stopID string) (Prediction, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	byStop, ok := f.predictions[tripID]
	if !ok {
		return Prediction{}, false
	}
	p, ok := byStop[stopID]
	return p, ok
}

type Departure struct {
	TripID             string
	RouteID            string
	RouteShortName     string
	Headsign           string
	DirectionID        string
	ArrivalTime        string
	DepartureTime      string
	ArrivalTimestamp   int64
	DepartureTimestamp int64
	Realtime           bool
	IsLastStop         bool
}

func (g *GTFS) Departures(group *StopGroup, limit int, after int64, feed *Feed) []Departure {
	if group == nil {
		return nil
	}
	if limit <= 0 {
		limit = 24
	}
	now := time.Now().In(g.Location)
	nowUnix := now.Unix()
	if after > nowUnix {
		nowUnix = after
	}
	until := nowUnix + 6*60*60

	dates := []string{
		now.AddDate(0, 0, -1).Format("20060102"),
		now.Format("20060102"),
		now.AddDate(0, 0, 1).Format("20060102"),
	}

	out := make([]Departure, 0, limit*2)
	for _, member := range group.Members {
		for _, ref := range g.StopTimesByStop[member] {
			trip := g.tripList[ref.Trip]
			if trip == nil {
				continue
			}
			sts := g.StopTimes[trip.ID]
			if int(ref.Index) >= len(sts) {
				continue
			}
			st := sts[ref.Index]
			for _, date := range dates {
				if !g.activeOn(trip.ServiceID, date) {
					continue
				}
				depart := g.ServiceMidnight(date).Unix() + int64(st.Departure)
				if depart < nowUnix || depart > until {
					continue
				}
				arrive := g.ServiceMidnight(date).Unix() + int64(st.Arrival)
				d := Departure{
					TripID:             trip.ID,
					RouteID:            g.Prefixed(trip.RouteID),
					RouteShortName:     g.RouteShort(trip.RouteID),
					Headsign:           trip.Headsign,
					DirectionID:        trip.DirectionID,
					ArrivalTime:        GTFSSeconds(st.Arrival),
					DepartureTime:      GTFSSeconds(st.Departure),
					ArrivalTimestamp:   arrive,
					DepartureTimestamp: depart,
					IsLastStop:         int(ref.Index) == len(sts)-1,
				}
				if feed != nil {
					if p, ok := feed.Prediction(trip.ID, st.StopID); ok {
						d.Realtime = true
						if p.Arrival > 0 {
							d.ArrivalTimestamp = p.Arrival
						}
						if p.Departure > 0 {
							d.DepartureTimestamp = p.Departure
						}
					}
				}
				out = append(out, d)
				break
			}
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].DepartureTimestamp < out[j].DepartureTimestamp })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (g *GTFS) Prefixed(routeID string) string {
	if g.Prefix == "" {
		return routeID
	}
	return g.Prefix + ":" + routeID
}

func (g *GTFS) RouteShort(routeID string) string {
	if r, ok := g.Routes[routeID]; ok && r.ShortName != "" {
		return r.ShortName
	}
	return routeID
}

func (g *GTFS) PredictionsFor(tripID string, feed *Feed, includePassed bool) []Prediction {
	sts := g.StopTimes[tripID]
	if len(sts) == 0 || feed == nil {
		return nil
	}
	now := time.Now().Unix()
	out := make([]Prediction, 0, len(sts))
	for _, st := range sts {
		p, ok := feed.Prediction(tripID, st.StopID)
		if !ok {
			continue
		}
		if p.Arrival == 0 {
			p.Arrival = p.Departure
		}
		if p.Departure == 0 {
			p.Departure = p.Arrival
		}
		if !includePassed && p.Departure < now {
			continue
		}
		p.Sequence = st.Sequence
		p.StopID = st.StopID
		out = append(out, p)
	}
	return out
}
