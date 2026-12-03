package amtrak

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"headways-server-template/server"
)

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testGTFS(t *testing.T) *server.GTFS {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "agency.txt", "agency_id,agency_name,agency_url,agency_timezone\nA,Amtrak,http://x,America/New_York\n")
	writeFile(t, dir, "routes.txt", "route_id,agency_id,route_short_name,route_long_name,route_type\n88,A,,Northeast Regional,2\n")
	writeFile(t, dir, "stops.txt", "stop_id,stop_name,stop_lat,stop_lon\nBOS,Boston,42.35,-71.06\nPHL,Philadelphia,39.95,-75.18\n")
	writeFile(t, dir, "trips.txt", "route_id,service_id,trip_id,trip_short_name,direction_id,shape_id,trip_headsign\n88,S1,179,179,1,,Philadelphia\n")
	writeFile(t, dir, "stop_times.txt", "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n179,19:38:00,19:38:00,BOS,1\n179,23:12:00,23:12:00,PHL,2\n")
	writeFile(t, dir, "calendar.txt", "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\nS1,1,1,1,1,1,1,1,20260101,20261231\n")
	g, err := server.LoadGTFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestProcessMapsAmtrakerTrain(t *testing.T) {
	g := testGTFS(t)
	trains := map[string][]train{"179": {{
		TrainNum: "179", TrainID: "179-2", RouteName: "Northeast Regional",
		Lat: 39.95, Lon: -75.18, Heading: "NE", Velocity: 45.5,
		TrainState: "Active", LastValTS: "2026-12-02T23:25:00-05:00", EventCode: "PHL",
		Stations: []station{
			{Code: "BOS", SchArr: "2026-12-02T19:38:00-05:00", SchDep: "2026-12-02T19:38:00-05:00", Arr: "2026-12-02T19:38:00-05:00", Dep: "2026-12-02T19:38:00-05:00"},
			{Code: "PHL", SchArr: "2026-12-02T23:12:00-05:00", SchDep: "2026-12-02T23:12:00-05:00", Arr: "2026-12-02T23:20:00-05:00", Dep: "2026-12-02T23:22:00-05:00"},
		},
	}}}

	vehicles, predictions := process(g, trains, time.Date(2026, 12, 3, 4, 25, 0, 0, time.UTC))
	if len(vehicles) != 1 {
		t.Fatalf("got %d vehicles, want 1", len(vehicles))
	}
	v := vehicles[0]
	if v.TripID != "179" || v.StopID != "PHL" || v.CurrentStopSequence != 2 {
		t.Fatalf("unexpected vehicle: %+v", v)
	}
	if v.Delay != 600 {
		t.Fatalf("got delay %d, want 600", v.Delay)
	}
	if v.Bearing == nil || *v.Bearing != 45 {
		t.Fatalf("got bearing %v, want 45", v.Bearing)
	}
	if v.Speed == nil || *v.Speed != 45.5*0.44704 {
		t.Fatalf("got speed %v", v.Speed)
	}
	p, ok := predictions["179"]["PHL"]
	if !ok {
		t.Fatal("missing PHL prediction")
	}
	want := time.Date(2026, 12, 3, 4, 22, 0, 0, time.UTC).Unix()
	if p.Departure != want {
		t.Fatalf("got departure %d, want %d", p.Departure, want)
	}
}

func TestFilterGTFSKeepsOnlyWantedRoutes(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "routes.txt", "route_id,route_long_name\n88,Northeast Regional\n40751,Acela\n77,Auto Train\n")
	writeFile(t, dir, "trips.txt", "route_id,trip_id\n88,179\n40751,2106\n77,53\n")
	writeFile(t, dir, "stop_times.txt", "trip_id,stop_id\n179,BOS\n2106,WAS\n53,LOR\n")

	if err := filterGTFS(dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"routes.txt": 2, "trips.txt": 2, "stop_times.txt": 2} {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		lines := 0
		for _, c := range body {
			if c == '\n' {
				lines++
			}
		}
		if lines != want+1 {
			t.Fatalf("%s has %d data rows, want %d", name, lines-1, want)
		}
	}
}
