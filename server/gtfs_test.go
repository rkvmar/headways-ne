package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMatchTripPicksTheActiveVariant(t *testing.T) {
	g := &GTFS{
		Trips: map[string]*Trip{
			"L1S1-6-00_005200_6..N04X003": {ID: "L1S1-6-00_005200_6..N04X003", ServiceID: "L1S1"},
			"L1S5-6-00_005200_6..N04X003": {ID: "L1S5-6-00_005200_6..N04X003", ServiceID: "L1S5"},
		},
		match:      map[string][]string{},
		calendar:   map[string]serviceRule{},
		exceptions: map[string]map[string]int{"L1S5": {"20261202": 1}},
		active:     map[string]map[string]bool{},
		Location:   time.UTC,
		Prefix:     "MBTA",
	}
	g.match["005200_6..N04X003"] = []string{
		"L1S1-6-00_005200_6..N04X003",
		"L1S5-6-00_005200_6..N04X003",
	}

	if got := g.MatchTrip("005200_6..N04X003", "20261202"); got != "L1S5-6-00_005200_6..N04X003" {
		t.Fatalf("got %q, want the service active on 20261202", got)
	}
	if got := g.MatchTrip("MBTA:005200_6..N04X003", "20261202"); got != "L1S5-6-00_005200_6..N04X003" {
		t.Fatalf("got %q, want the prefixed realtime id to match the same trip", got)
	}
	if got := g.MatchTrip("MBTA:L1S5-6-00_005200_6..N04X003", "20261202"); got != "L1S5-6-00_005200_6..N04X003" {
		t.Fatalf("got %q, want an exact prefixed trip id to keep its own trip", got)
	}
	if got := g.MatchTrip("005200_6..N04X003", ""); got != "L1S1-6-00_005200_6..N04X003" {
		t.Fatalf("got %q, want the first variant when no date is known", got)
	}
}

func TestMatchKey(t *testing.T) {
	if got := matchKey("L1S1-6-1092-S12_005200_6..N04X003"); got != "005200_6..N04X003" {
		t.Fatalf("got %q", got)
	}
	if got := matchKey("GS.S01R"); got != "GS.S01R" {
		t.Fatalf("got %q", got)
	}
}

func TestGTFSTimes(t *testing.T) {
	if got := parseGTFSSeconds("25:23:30"); got != 25*3600+23*60+30 {
		t.Fatalf("got %d", got)
	}
	if got := GTFSSeconds(25*3600 + 23*60 + 30); got != "25:23:30" {
		t.Fatalf("got %q", got)
	}
	if got := parseGTFSSeconds(""); got != -1 {
		t.Fatalf("got %d", got)
	}
}

func TestScanTableStripsBOM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trips.txt")
	if err := os.WriteFile(path, []byte("\ufefftrip_id,route_id\n1950577,16462\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := scanTable(path, func(rec []string, col map[string]int) {
		got = field(rec, col, "trip_id")
	}); err != nil {
		t.Fatal(err)
	}
	if got != "1950577" {
		t.Fatalf("got %q, want %q", got, "1950577")
	}
}

func TestStopTimesByStopRefsResolve(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"agency.txt": "agency_id,agency_name,agency_url,agency_timezone\nA,A,http://x,UTC\n",
		"routes.txt": "route_id,route_short_name\nR,R\n",
		"stops.txt":  "stop_id,stop_name\nS1,One\nS2,Two\n",
		"trips.txt":  "trip_id,route_id,service_id\nT1,R,WK\nT2,R,WK\n",
		"stop_times.txt": "trip_id,stop_id,stop_sequence,arrival_time,departure_time\n" +
			"T1,S2,2,08:10:00,08:10:00\nT1,S1,1,08:00:00,08:00:00\n" +
			"T2,S1,1,09:00:00,09:00:00\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g, err := LoadGTFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	for stopID, refs := range g.StopTimesByStop {
		for _, ref := range refs {
			trip := g.tripList[ref.Trip]
			if trip == nil {
				t.Fatalf("%s: ref has no trip", stopID)
			}
			if got := g.StopTimes[trip.ID][ref.Index].StopID; got != stopID {
				t.Fatalf("%s: ref points at stop %s", stopID, got)
			}
		}
	}
	if n := len(g.StopTimesByStop["S1"]); n != 2 {
		t.Fatalf("S1 has %d refs, want 2", n)
	}
	if n := len(g.StopTimesByStop["S2"]); n != 1 {
		t.Fatalf("S2 has %d refs, want 1", n)
	}
	if sts := g.StopTimes["T1"]; len(sts) != 2 || sts[0].StopID != "S1" {
		t.Fatalf("T1 stop times not sorted by sequence: %+v", sts)
	}
}

func TestShapeFallbackUsesRouteDirection(t *testing.T) {
	g := &GTFS{shapeByRoute: map[string]string{"6|0": "6..N01R"}}
	if got := g.ShapeForTrip(&Trip{RouteID: "6", DirectionID: "0"}); got != "6..N01R" {
		t.Fatalf("got %q", got)
	}
	if got := g.ShapeForTrip(&Trip{RouteID: "6", DirectionID: "0", ShapeID: "own"}); got != "own" {
		t.Fatalf("got %q", got)
	}
}
