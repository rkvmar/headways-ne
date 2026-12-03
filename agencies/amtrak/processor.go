package amtrak

import (
	"time"

	"headways-server-template/server"
)

var routeNames = map[string]bool{
	"Acela":              true,
	"Northeast Regional": true,
}

type train struct {
	TrainNum   string    `json:"trainNum"`
	TrainID    string    `json:"trainID"`
	RouteName  string    `json:"routeName"`
	Lat        float64   `json:"lat"`
	Lon        float64   `json:"lon"`
	Heading    string    `json:"heading"`
	Velocity   float64   `json:"velocity"`
	TrainState string    `json:"trainState"`
	LastValTS  string    `json:"lastValTS"`
	EventCode  string    `json:"eventCode"`
	Stations   []station `json:"stations"`
}

type station struct {
	Code   string `json:"code"`
	SchArr string `json:"schArr"`
	SchDep string `json:"schDep"`
	Arr    string `json:"arr"`
	Dep    string `json:"dep"`
	Bus    bool   `json:"bus"`
}

func process(g *server.GTFS, trains map[string][]train, now time.Time) ([]*server.Vehicle, map[string]map[string]server.Prediction) {
	predictions := map[string]map[string]server.Prediction{}
	vehicles := []*server.Vehicle{}
	seen := map[string]bool{}

	for _, list := range trains {
		for _, t := range list {
			if !routeNames[t.RouteName] || t.TrainState == "Completed" || len(t.Stations) == 0 {
				continue
			}
			date := serviceDate(t.Stations[0].SchDep, g, now)
			tripID := findTrip(g, t.TrainNum, date)
			if tripID == "" || seen[tripID] {
				continue
			}
			trip := g.Trips[tripID]
			schedule := g.StopTimes[tripID]
			if trip == nil || len(schedule) == 0 {
				continue
			}
			seen[tripID] = true

			midnight := g.ServiceMidnight(date).Unix()
			byStop := make(map[string]server.StopTime, len(schedule))
			for _, st := range schedule {
				byStop[st.StopID] = st
			}
			for _, s := range t.Stations {
				st, ok := byStop[s.Code]
				if !ok {
					continue
				}
				arrival := parseTime(s.Arr)
				if arrival == 0 {
					arrival = parseTime(s.SchArr)
				}
				departure := parseTime(s.Dep)
				if departure == 0 {
					departure = parseTime(s.SchDep)
				}
				if arrival == 0 && departure == 0 {
					continue
				}
				if arrival == 0 {
					arrival = departure
				}
				if departure == 0 {
					departure = arrival
				}
				if predictions[tripID] == nil {
					predictions[tripID] = map[string]server.Prediction{}
				}
				predictions[tripID][st.StopID] = server.Prediction{
					StopID: st.StopID, Sequence: st.Sequence,
					Arrival: arrival, Departure: departure,
				}
			}

			stopID := t.EventCode
			seq := 0
			delay := 0
			if st, ok := byStop[t.EventCode]; ok {
				stopID = st.StopID
				seq = st.Sequence
				scheduled := midnight + int64(st.Departure)
				if st.Departure < 0 {
					scheduled = midnight + int64(st.Arrival)
				}
				if p, ok := predictions[tripID][st.StopID]; ok {
					predicted := p.Departure
					if predicted == 0 {
						predicted = p.Arrival
					}
					delay = int(predicted - scheduled)
					if delay > 7200 || delay < -7200 {
						delay = 0
					}
				}
			}

			stopName := ""
			if stop := g.Stops[stopID]; stop != nil {
				stopName = stop.Name
			}

			var bearing, speed *float64
			if deg, ok := compass[t.Heading]; ok {
				bearing = &deg
			}
			if t.Velocity > 0 {
				s := t.Velocity * 0.44704 // amtraker reports mph; GTFS-RT uses m/s
				speed = &s
			}

			ts := parseTime(t.LastValTS)
			if ts == 0 {
				ts = now.Unix()
			}

			vehicles = append(vehicles, &server.Vehicle{
				EntityID:            t.TrainID,
				VehicleID:           t.TrainNum,
				TripID:              tripID,
				RouteID:             trip.RouteID,
				RouteShortName:      g.RouteShort(trip.RouteID),
				DirectionID:         atoi(trip.DirectionID),
				Delay:               delay,
				Headsign:            trip.Headsign,
				ServiceID:           trip.ServiceID,
				ShapeID:             g.ShapeForTrip(trip),
				BlockID:             trip.BlockID,
				TripShortName:       trip.ShortName,
				StartTime:           server.GTFSSeconds(schedule[0].Departure),
				StartDate:           date,
				Lat:                 t.Lat,
				Lon:                 t.Lon,
				Bearing:             bearing,
				Speed:               speed,
				Timestamp:           ts,
				StopID:              stopID,
				StopName:            stopName,
				CurrentStopSequence: seq,
			})
		}
	}
	return vehicles, predictions
}

func findTrip(g *server.GTFS, num, date string) string {
	active := g.ServicesOn(date)
	for id, trip := range g.Trips {
		if trip.ShortName == num && active[trip.ServiceID] {
			return id
		}
	}
	return ""
}

func serviceDate(s string, g *server.GTFS, now time.Time) string {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Format("20060102")
	}
	return now.In(g.Location).Format("20060102")
}

func parseTime(s string) int64 {
	if s == "" {
		return 0
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0
	}
	return t.Unix()
}

var compass = map[string]float64{
	"N": 0, "NE": 45, "E": 90, "SE": 135,
	"S": 180, "SW": 225, "W": 270, "NW": 315,
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return n
		}
		n = n*10 + int(r-'0')
	}
	return n
}
