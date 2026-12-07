package server

import (
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type AgencyRow struct {
	ID, Name, URL, Timezone, Lang, Phone string
}

type RouteRow struct {
	ID, AgencyID, ShortName, LongName, Desc, Type, URL, Color, TextColor string
}

type Stop struct {
	ID, Name, Parent string
	Lat, Lon         float64
}

type Trip struct {
	ID, RouteID, ServiceID, Headsign, DirectionID, ShapeID, BlockID, ShortName string
	index                                                                      int32
}

type StopTime struct {
	StopID    string
	Sequence  int
	Arrival   int
	Departure int
}

// stopRef points into GTFS.tripList and a trip's StopTimes.
type stopRef struct {
	Trip  int32
	Index int32
}

type ShapePoint struct{ Lat, Lon float64 }

type StopGroup struct {
	ID      string
	Name    string
	Lat     float64
	Lon     float64
	Members []string
	Routes  []string
}

type serviceRule struct {
	Days       [7]bool
	Start, End string
}

type GTFS struct {
	Location        *time.Location
	Agencies        []AgencyRow
	Routes          map[string]RouteRow
	Stops           map[string]*Stop
	Trips           map[string]*Trip
	StopTimes       map[string][]StopTime
	StopTimesByStop map[string][]stopRef
	Shapes          map[string][]ShapePoint
	Groups          map[string]*StopGroup
	StopGroupID     map[string]string

	Prefix string

	calendar     map[string]serviceRule
	exceptions   map[string]map[string]int
	match        map[string][]string
	shapeByRoute map[string]string
	tripList     []*Trip

	mu     sync.Mutex
	active map[string]map[string]bool
}

func LoadGTFS(dir string) (*GTFS, error) {
	g := &GTFS{
		Routes:          map[string]RouteRow{},
		Stops:           map[string]*Stop{},
		Trips:           map[string]*Trip{},
		StopTimes:       map[string][]StopTime{},
		StopTimesByStop: map[string][]stopRef{},
		Shapes:          map[string][]ShapePoint{},
		Groups:          map[string]*StopGroup{},
		StopGroupID:     map[string]string{},
		calendar:        map[string]serviceRule{},
		exceptions:      map[string]map[string]int{},
		match:           map[string][]string{},
		shapeByRoute:    map[string]string{},
		active:          map[string]map[string]bool{},
		Location:        time.UTC,
	}

	if err := scanTable(filepath.Join(dir, "agency.txt"), func(rec []string, col map[string]int) {
		g.Agencies = append(g.Agencies, AgencyRow{
			ID: field(rec, col, "agency_id"), Name: field(rec, col, "agency_name"),
			URL: field(rec, col, "agency_url"), Timezone: field(rec, col, "agency_timezone"),
			Lang: field(rec, col, "agency_lang"), Phone: field(rec, col, "agency_phone"),
		})
		if tz := field(rec, col, "agency_timezone"); tz != "" {
			if loc, err := time.LoadLocation(tz); err == nil {
				g.Location = loc
			}
		}
	}); err != nil {
		return nil, err
	}

	if err := scanTable(filepath.Join(dir, "routes.txt"), func(rec []string, col map[string]int) {
		r := RouteRow{
			ID: field(rec, col, "route_id"), AgencyID: field(rec, col, "agency_id"),
			ShortName: field(rec, col, "route_short_name"), LongName: field(rec, col, "route_long_name"),
			Desc: field(rec, col, "route_desc"), Type: field(rec, col, "route_type"),
			URL: field(rec, col, "route_url"), Color: field(rec, col, "route_color"),
			TextColor: field(rec, col, "route_text_color"),
		}
		if r.ID != "" {
			g.Routes[r.ID] = r
		}
	}); err != nil {
		return nil, err
	}

	if err := scanTable(filepath.Join(dir, "stops.txt"), func(rec []string, col map[string]int) {
		id := field(rec, col, "stop_id")
		if id == "" {
			return
		}
		lat, _ := strconv.ParseFloat(strings.TrimSpace(field(rec, col, "stop_lat")), 64)
		lon, _ := strconv.ParseFloat(strings.TrimSpace(field(rec, col, "stop_lon")), 64)
		g.Stops[id] = &Stop{
			ID: id, Name: field(rec, col, "stop_name"),
			Parent: field(rec, col, "parent_station"), Lat: lat, Lon: lon,
		}
	}); err != nil {
		return nil, err
	}

	if err := scanTable(filepath.Join(dir, "trips.txt"), func(rec []string, col map[string]int) {
		id := field(rec, col, "trip_id")
		if id == "" {
			return
		}
		t := &Trip{
			ID: id, RouteID: field(rec, col, "route_id"), ServiceID: field(rec, col, "service_id"),
			Headsign: field(rec, col, "trip_headsign"), DirectionID: field(rec, col, "direction_id"),
			ShapeID: field(rec, col, "shape_id"), BlockID: field(rec, col, "block_id"),
			ShortName: field(rec, col, "trip_short_name"),
		}
		t.index = int32(len(g.tripList))
		g.Trips[id] = t
		g.tripList = append(g.tripList, t)
		key := matchKey(id)
		g.match[key] = append(g.match[key], id)
	}); err != nil {
		return nil, err
	}
	for key := range g.match {
		sort.Strings(g.match[key])
	}

	if err := scanTable(filepath.Join(dir, "stop_times.txt"), func(rec []string, col map[string]int) {
		tripID := field(rec, col, "trip_id")
		if tripID == "" {
			return
		}
		if t := g.Trips[tripID]; t != nil {
			tripID = t.ID
		}
		// Share the canonical stop string; stop_times has a row per stop per trip,
		// so retaining each CSV copy costs hundreds of MB.
		stopID := field(rec, col, "stop_id")
		if s := g.Stops[stopID]; s != nil {
			stopID = s.ID
		}
		seq, _ := strconv.Atoi(field(rec, col, "stop_sequence"))
		g.StopTimes[tripID] = append(g.StopTimes[tripID], StopTime{
			StopID: stopID, Sequence: seq,
			Arrival:   parseGTFSSeconds(field(rec, col, "arrival_time")),
			Departure: parseGTFSSeconds(field(rec, col, "departure_time")),
		})
	}); err != nil {
		return nil, err
	}
	for id := range g.StopTimes {
		sts := g.StopTimes[id]
		sort.Slice(sts, func(i, j int) bool { return sts[i].Sequence < sts[j].Sequence })
		trip := g.Trips[id]
		if trip == nil {
			continue
		}
		for i, st := range sts {
			g.StopTimesByStop[st.StopID] = append(g.StopTimesByStop[st.StopID], stopRef{Trip: trip.index, Index: int32(i)})
		}
	}

	if err := scanTable(filepath.Join(dir, "shapes.txt"), func(rec []string, col map[string]int) {
		id := field(rec, col, "shape_id")
		if id == "" {
			return
		}
		lat, _ := strconv.ParseFloat(field(rec, col, "shape_pt_lat"), 64)
		lon, _ := strconv.ParseFloat(field(rec, col, "shape_pt_lon"), 64)
		g.Shapes[id] = append(g.Shapes[id], ShapePoint{Lat: lat, Lon: lon})
	}); err != nil {
		log.Printf("gtfs: shapes.txt: %v", err)
	}

	if err := scanTable(filepath.Join(dir, "calendar.txt"), func(rec []string, col map[string]int) {
		id := field(rec, col, "service_id")
		if id == "" {
			return
		}
		r := serviceRule{Start: field(rec, col, "start_date"), End: field(rec, col, "end_date")}
		for i, d := range []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"} {
			r.Days[i] = field(rec, col, d) == "1"
		}
		g.calendar[id] = r
	}); err != nil {
		log.Printf("gtfs: calendar.txt: %v", err)
	}

	if err := scanTable(filepath.Join(dir, "calendar_dates.txt"), func(rec []string, col map[string]int) {
		id := field(rec, col, "service_id")
		date := field(rec, col, "date")
		if id == "" || date == "" {
			return
		}
		if g.exceptions[id] == nil {
			g.exceptions[id] = map[string]int{}
		}
		n, _ := strconv.Atoi(field(rec, col, "exception_type"))
		g.exceptions[id][date] = n
	}); err != nil {
		log.Printf("gtfs: calendar_dates.txt: %v", err)
	}

	g.buildStopGroups()
	g.buildRouteShapes()
	return g, nil
}

func (g *GTFS) buildRouteShapes() {
	for _, trip := range g.Trips {
		if trip.ShapeID == "" {
			continue
		}
		key := trip.RouteID + "|" + trip.DirectionID
		current := g.shapeByRoute[key]
		if current == "" || len(g.Shapes[trip.ShapeID]) > len(g.Shapes[current]) {
			g.shapeByRoute[key] = trip.ShapeID
		}
	}
}

func (g *GTFS) ShapeForTrip(trip *Trip) string {
	if trip == nil {
		return ""
	}
	if trip.ShapeID != "" {
		return trip.ShapeID
	}
	return g.shapeByRoute[trip.RouteID+"|"+trip.DirectionID]
}

func (g *GTFS) buildStopGroups() {
	routesPerStop := map[string]map[string]bool{}
	for tripID, sts := range g.StopTimes {
		trip := g.Trips[tripID]
		if trip == nil {
			continue
		}
		for _, st := range sts {
			set := routesPerStop[st.StopID]
			if set == nil {
				set = map[string]bool{}
				routesPerStop[st.StopID] = set
			}
			set[trip.RouteID] = true
		}
	}

	members := map[string][]string{}
	for id, s := range g.Stops {
		key := id
		if s.Parent != "" {
			if _, ok := g.Stops[s.Parent]; ok {
				key = s.Parent
			}
		}
		members[key] = append(members[key], id)
	}

	for key, ids := range members {
		rep := g.Stops[key]
		if rep == nil {
			rep = g.Stops[ids[0]]
		}
		var routes []string
		seen := map[string]bool{}
		for _, id := range ids {
			for route := range routesPerStop[id] {
				if !seen[route] {
					seen[route] = true
					routes = append(routes, route)
				}
			}
		}
		if len(routes) == 0 {
			continue
		}
		sort.Strings(routes)
		sort.Strings(ids)
		g.Groups[key] = &StopGroup{
			ID: key, Name: rep.Name, Lat: rep.Lat, Lon: rep.Lon, Members: ids, Routes: routes,
		}
		for _, id := range ids {
			g.StopGroupID[id] = key
		}
	}
}

func (g *GTFS) GroupFor(stopID string) *StopGroup {
	if key, ok := g.StopGroupID[stopID]; ok {
		return g.Groups[key]
	}
	return g.Groups[stopID]
}

func (g *GTFS) MatchTrip(rtTripID, startDate string) string {
	rtTripID = strings.TrimPrefix(rtTripID, g.Prefix+":")
	if _, ok := g.Trips[rtTripID]; ok {
		return rtTripID
	}
	ids := g.match[rtTripID]
	if len(ids) == 0 {
		ids = g.match[matchKey(rtTripID)]
	}
	if len(ids) == 0 {
		return ""
	}
	if startDate != "" {
		for _, id := range ids {
			if trip := g.Trips[id]; trip != nil && g.activeOn(trip.ServiceID, startDate) {
				return id
			}
		}
	}
	return ids[0]
}

func matchKey(id string) string {
	if i := strings.IndexByte(id, '_'); i >= 0 {
		return id[i+1:]
	}
	return id
}

func (g *GTFS) activeOn(serviceID, date string) bool {
	g.mu.Lock()
	set := g.active[date]
	g.mu.Unlock()
	if set == nil {
		set = g.servicesOn(date)
	}
	return set[serviceID]
}

func (g *GTFS) servicesOn(date string) map[string]bool {
	g.mu.Lock()
	if set, ok := g.active[date]; ok {
		g.mu.Unlock()
		return set
	}
	g.mu.Unlock()

	day, err := time.ParseInLocation("20060102", date, g.Location)
	if err != nil {
		return map[string]bool{}
	}
	set := map[string]bool{}
	for serviceID, rule := range g.calendar {
		if date >= rule.Start && date <= rule.End && rule.Days[day.Weekday()] {
			set[serviceID] = true
		}
	}
	for serviceID, dates := range g.exceptions {
		if code, ok := dates[date]; ok {
			if code == 1 {
				set[serviceID] = true
			} else if code == 2 {
				delete(set, serviceID)
			}
		}
	}

	g.mu.Lock()
	g.active[date] = set
	g.mu.Unlock()
	return set
}

func (g *GTFS) ServicesOn(date string) map[string]bool { return g.servicesOn(date) }

func (g *GTFS) ServiceMidnight(date string) time.Time {
	t, err := time.ParseInLocation("20060102", date, g.Location)
	if err != nil {
		return time.Now().In(g.Location)
	}
	return t
}

func field(rec []string, col map[string]int, name string) string {
	if i, ok := col[name]; ok && i < len(rec) {
		return rec[i]
	}
	return ""
}

func scanTable(path string, fn func(rec []string, col map[string]int)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	header, err := r.Read()
	if err != nil {
		return err
	}
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\ufeff")
	}
	col := make(map[string]int, len(header))
	for i, h := range header {
		col[h] = i
	}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		fn(rec, col)
	}
	return nil
}

func parseGTFSSeconds(s string) int {
	if s == "" {
		return -1
	}
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return -1
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	sec, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return -1
	}
	return h*3600 + m*60 + sec
}

func gtfsTimeString(sec int) string {
	if sec < 0 {
		return ""
	}
	return fmt.Sprintf("%02d:%02d:%02d", sec/3600, (sec%3600)/60, sec%60)
}

func GTFSSeconds(sec int) string { return gtfsTimeString(sec) }
