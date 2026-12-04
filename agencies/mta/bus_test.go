package mta

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"

	"headways-server-template/server"
)

func testZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestStyleBusRoutes(t *testing.T) {
	g := &server.GTFS{Routes: map[string]server.RouteRow{
		"B44+": {ID: "B44+", ShortName: "B44-SBS", Color: "B933AD"},
		"M34+": {ID: "M34+", ShortName: "M34-SBS", Color: "EE352E"},
		"B1":   {ID: "B1", ShortName: "B1", Color: "00AEEF"},
	}}
	styleBusRoutes(g)
	for id, want := range map[string]string{"B44+": "B44+", "M34+": "M34+"} {
		if r := g.Routes[id]; r.ShortName != want || r.Color != "00A8D6" {
			t.Errorf("%s: got %+v", id, r)
		}
	}
	if r := g.Routes["B1"]; r.ShortName != "B1" || r.Color != "00AEEF" {
		t.Errorf("B1 changed: %+v", r)
	}
}

func TestMergeBusZips(t *testing.T) {
	dir := t.TempDir()
	bronx := testZip(t, map[string]string{
		"agency.txt": "agency_id,agency_name,agency_url,agency_timezone\nMTA NYCT,NYCT,http://x,America/New_York\n",
		"routes.txt": "route_id,agency_id,route_short_name,route_long_name,route_type\nB1,MTA NYCT,B1,Bay Ridge,3\n",
		"stops.txt":  "stop_id,stop_name,stop_lat,stop_lon\nS1,One,  40.1, -73.1\n",
		"trips.txt":  "route_id,service_id,trip_id,trip_headsign,direction_id,shape_id\nB1,WK,T1,One,0,SH1\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
			"T1,10:00:00,10:00:00,S1,1\n",
		"shapes.txt": "shape_id,shape_pt_lat,shape_pt_lon,shape_pt_sequence\nSH1,40.1,-73.1,1\n",
		"calendar.txt": "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
			"WK,1,1,1,1,1,0,0,20260101,20261231\n",
	})
	queens := testZip(t, map[string]string{
		"agency.txt": "agency_id,agency_name,agency_url,agency_timezone\nMTABC,MTA Bus Company,http://x,America/New_York\n",
		"routes.txt": "route_id,agency_id,route_short_name,route_long_name,route_type\n" +
			"B1,MTA NYCT,B1,Bay Ridge,3\nQ1,MTABC,Q1,Queens,3\n",
		"stops.txt": "stop_id,stop_name,stop_lat,stop_lon\nS1,One,  40.1, -73.1\nS2,Two,  40.2, -73.2\n",
		"trips.txt": "route_id,service_id,trip_id,trip_headsign,direction_id,shape_id\nQ1,WE,T2,Two,0,SH2\n",
		"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
			"T2,11:00:00,11:00:00,S1,1\nT2,11:05:00,11:05:00,S2,2\n",
		"shapes.txt": "shape_id,shape_pt_lat,shape_pt_lon,shape_pt_sequence\nSH2,40.1,-73.1,1\nSH2,40.2,-73.2,2\n",
		"calendar.txt": "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
			"WE,1,1,1,1,1,0,0,20260101,20261231\n",
	})

	tables := map[string]*mergeTable{}
	for _, data := range [][]byte{bronx, queens} {
		if err := mergeZip(data, dir, tables); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range tables {
		table.wr.Flush()
		if err := table.wr.Error(); err != nil {
			t.Fatal(err)
		}
		if err := table.file.Close(); err != nil {
			t.Fatal(err)
		}
	}

	for name, want := range map[string]int{
		"agency.txt": 2, "routes.txt": 2, "stops.txt": 2,
		"trips.txt": 2, "stop_times.txt": 3, "shapes.txt": 3,
		"calendar.txt": 2,
	} {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		rows, err := csv.NewReader(f).ReadAll()
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if got := len(rows) - 1; got != want {
			t.Errorf("%s: got %d rows, want %d", name, got, want)
		}
	}

	g, err := server.LoadGTFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Trips) != 2 || len(g.StopTimes["T2"]) != 2 {
		t.Fatalf("got %d trips, %d T2 stop times", len(g.Trips), len(g.StopTimes["T2"]))
	}
	if stop := g.Stops["S1"]; stop == nil || stop.Lat != 40.1 || stop.Lon != -73.1 {
		t.Fatalf("stop S1: %+v, want trimmed coordinates", stop)
	}
}
