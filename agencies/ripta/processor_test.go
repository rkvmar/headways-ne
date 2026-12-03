package ripta

import (
	"testing"
	"time"

	gtfs "github.com/MobilityData/gtfs-realtime-bindings/golang/gtfs"
	"google.golang.org/protobuf/proto"

	"headways-server-template/server"
)

func TestProcessConvertsDelayToAbsoluteTimes(t *testing.T) {
	delay := int32(120)
	departure := 23*3600 + 57*60
	g := &server.GTFS{
		Location: time.UTC,
		Trips: map[string]*server.Trip{
			"4909762": {ID: "4909762", RouteID: "60"},
		},
		StopTimes: map[string][]server.StopTime{
			"4909762": {{StopID: "1384", Sequence: 1, Arrival: departure, Departure: departure}},
		},
		Stops:  map[string]*server.Stop{"1384": {ID: "1384", Name: "Test"}},
		Routes: map[string]server.RouteRow{},
	}
	msg := &gtfs.FeedMessage{Entity: []*gtfs.FeedEntity{{
		Id: proto.String("entity"),
		TripUpdate: &gtfs.TripUpdate{
			Trip: &gtfs.TripDescriptor{
				TripId:    proto.String("4909762"),
				StartDate: proto.String("20261202"),
			},
			StopTimeUpdate: []*gtfs.TripUpdate_StopTimeUpdate{{
				StopId:    proto.String("1384"),
				Departure: &gtfs.TripUpdate_StopTimeEvent{Delay: &delay},
			}},
		},
	}}}

	_, predictions := process(g, []*gtfs.FeedMessage{msg}, time.Date(2026, 12, 2, 23, 0, 0, 0, time.UTC))
	p, ok := predictions["4909762"]["1384"]
	if !ok {
		t.Fatal("missing prediction")
	}
	midnight := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC).Unix()
	want := midnight + int64(departure) + int64(delay)
	if p.Arrival != want || p.Departure != want {
		t.Fatalf("got arrival %d departure %d, want %d", p.Arrival, p.Departure, want)
	}
	if p.Sequence != 1 {
		t.Fatalf("got sequence %d, want 1", p.Sequence)
	}
}
