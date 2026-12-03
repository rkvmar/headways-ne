package mta

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	gtfs "github.com/MobilityData/gtfs-realtime-bindings/golang/gtfs"
	"google.golang.org/protobuf/proto"

	"headways-server-template/server"
)

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// MNR's static feed has no calendar.txt, only calendar_dates.txt.
func testGTFS(t *testing.T) *server.GTFS {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "agency.txt", "agency_id,agency_name,agency_url,agency_timezone\n1,Metro-North,http://x,America/New_York\n")
	writeFile(t, dir, "routes.txt", "route_id,agency_id,route_long_name,route_type\n3,1,New Haven,2\n")
	writeFile(t, dir, "stops.txt", "stop_id,stop_name,stop_lat,stop_lon\n1,Grand Central,40.75,-73.97\n4,Harlem-125 St,40.80,-73.94\n")
	writeFile(t, dir, "trips.txt", "route_id,service_id,trip_id,trip_headsign,trip_short_name,direction_id,shape_id\n3,S1,T1,New Haven,1244,0,S\n")
	writeFile(t, dir, "stop_times.txt", "trip_id,arrival_time,departure_time,stop_id,stop_sequence\nT1,16:04:00,16:04:00,1,1\nT1,16:10:00,16:10:00,4,2\n")
	writeFile(t, dir, "calendar_dates.txt", "service_id,date,exception_type\nS1,20261203,1\n")
	writeFile(t, dir, "shapes.txt", "shape_id,shape_pt_lat,shape_pt_lon,shape_pt_sequence\nS,40.75,-73.97,1\nS,40.80,-73.94,2\nS,40.85,-73.91,3\nS,40.90,-73.88,4\n")
	g, err := server.LoadGTFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestMNRMatchTrip(t *testing.T) {
	g := testGTFS(t)
	a := newMNR()

	if got := a.matchTrip(g, &gtfs.TripDescriptor{TripId: proto.String("1244")}, "20261203", nil); got != "T1" {
		t.Fatalf("short name match got %q, want T1", got)
	}
	desc := &gtfs.TripDescriptor{
		TripId:    proto.String("3282867"),
		RouteId:   proto.String("3"),
		StartTime: proto.String("16:04:00"),
	}
	if got := a.matchTrip(g, desc, "20261203", []string{"1", "4"}); got != "T1" {
		t.Fatalf("schedule match got %q, want T1", got)
	}
}

func TestTrimShapesCutsToTripEndpoints(t *testing.T) {
	g := testGTFS(t)
	trimShapes(g)
	trip := g.Trips["T1"]
	pts := g.Shapes[trip.ShapeID]
	if len(pts) != 2 {
		t.Fatalf("got %d shape points, want 2", len(pts))
	}
	if pts[1].Lat != 40.80 {
		t.Fatalf("shape ends at lat %v, want 40.80", pts[1].Lat)
	}
}

func TestMNRProcessDerivesPosition(t *testing.T) {
	g := testGTFS(t)
	a := newMNR()
	loc, _ := time.LoadLocation("America/New_York")
	at := time.Date(2026, 12, 3, 16, 8, 0, 0, loc)

	update := &gtfs.FeedEntity{Id: proto.String("u"), TripUpdate: &gtfs.TripUpdate{
		Trip: &gtfs.TripDescriptor{
			TripId:    proto.String("3282867"),
			RouteId:   proto.String("3"),
			StartTime: proto.String("16:04:00"),
			StartDate: proto.String("20261203"),
		},
		StopTimeUpdate: []*gtfs.TripUpdate_StopTimeUpdate{
			{StopId: proto.String("1"), Arrival: &gtfs.TripUpdate_StopTimeEvent{Time: proto.Int64(at.Add(-4 * time.Minute).Unix())}},
			{StopId: proto.String("4"), Arrival: &gtfs.TripUpdate_StopTimeEvent{Time: proto.Int64(at.Add(4 * time.Minute).Unix())}},
		},
	}}
	vehicle := &gtfs.FeedEntity{Id: proto.String("v"), Vehicle: &gtfs.VehiclePosition{
		Trip:      &gtfs.TripDescriptor{TripId: proto.String("1244")},
		Timestamp: proto.Uint64(uint64(at.Unix())),
	}}

	vehicles, predictions := process(g, []*gtfs.FeedMessage{{Entity: []*gtfs.FeedEntity{update, vehicle}}}, at, func(desc *gtfs.TripDescriptor, date string, stops []string) string {
		return a.matchTrip(g, desc, date, stops)
	})
	if _, ok := predictions["T1"]["4"]; !ok {
		t.Fatal("missing prediction for T1 at stop 4")
	}
	if len(vehicles) != 1 {
		t.Fatalf("got %d vehicles, want 1", len(vehicles))
	}
	v := vehicles[0]
	if v.TripID != "T1" || v.StopID != "1" || v.CurrentStopSequence != 1 {
		t.Fatalf("unexpected vehicle: %+v", v)
	}
	if math.Abs(v.Lat-40.775) > 0.001 || math.Abs(v.Lon-(-73.955)) > 0.001 {
		t.Fatalf("got position %.5f,%.5f, want halfway between stops", v.Lat, v.Lon)
	}
}
