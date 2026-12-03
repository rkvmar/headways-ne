package septa

import (
	"time"

	gtfs "github.com/MobilityData/gtfs-realtime-bindings/golang/gtfs"

	"headways-server-template/server"
)

func process(g *server.GTFS, msgs []*gtfs.FeedMessage, now time.Time) ([]*server.Vehicle, map[string]map[string]server.Prediction) {
	predictions := map[string]map[string]server.Prediction{}

	for _, msg := range msgs {
		for _, entity := range msg.GetEntity() {
			update := entity.GetTripUpdate()
			if update == nil {
				continue
			}
			date := update.GetTrip().GetStartDate()
			if date == "" {
				date = now.In(g.Location).Format("20060102")
			}
			tripID := g.MatchTrip(update.GetTrip().GetTripId(), date)
			if tripID == "" {
				continue
			}
			schedule := g.StopTimes[tripID]
			midnight := g.ServiceMidnight(date).Unix()
			byStop := map[string]server.StopTime{}
			for _, st := range schedule {
				byStop[st.StopID] = st
			}
			for _, stu := range update.GetStopTimeUpdate() {
				if stu.GetScheduleRelationship() != gtfs.TripUpdate_StopTimeUpdate_SCHEDULED {
					continue
				}
				st, ok := byStop[stu.GetStopId()]
				if !ok {
					for _, s := range schedule {
						if s.Sequence == int(stu.GetStopSequence()) {
							st, ok = s, true
							break
						}
					}
				}
				if !ok {
					continue
				}
				stopID := st.StopID
				arrival := stu.GetArrival().GetTime()
				departure := stu.GetDeparture().GetTime()
				// SEPTA rail sends only a delay, so derive the absolute times from the schedule.
				if arrival == 0 && departure == 0 {
					delay, ok := stopDelay(stu)
					if !ok {
						continue
					}
					arrival = midnight + int64(st.Arrival) + int64(delay)
					departure = midnight + int64(st.Departure) + int64(delay)
				}
				if arrival == 0 {
					arrival = departure
				}
				if departure == 0 {
					departure = arrival
				}
				if departure == 0 {
					continue
				}
				if predictions[tripID] == nil {
					predictions[tripID] = map[string]server.Prediction{}
				}
				predictions[tripID][stopID] = server.Prediction{
					StopID: stopID, Sequence: st.Sequence,
					Arrival: arrival, Departure: departure,
				}
			}
		}
	}

	vehicles := []*server.Vehicle{}
	for _, msg := range msgs {
		for _, entity := range msg.GetEntity() {
			veh := entity.GetVehicle()
			if veh == nil {
				continue
			}
			date := veh.GetTrip().GetStartDate()
			if date == "" {
				date = now.In(g.Location).Format("20060102")
			}
			tripID := g.MatchTrip(veh.GetTrip().GetTripId(), date)
			trip := g.Trips[tripID]
			if trip == nil {
				continue
			}

			pos := veh.GetPosition()
			lat, lon := float64(pos.GetLatitude()), float64(pos.GetLongitude())
			if lat == 0 && lon == 0 {
				continue
			}
			var bearing, speed *float64
			if pos.Bearing != nil {
				b := float64(pos.GetBearing())
				bearing = &b
			}
			if pos.Speed != nil {
				s := float64(pos.GetSpeed())
				speed = &s
			}

			schedule := g.StopTimes[tripID]
			stopID := veh.GetStopId()
			seq := int(veh.GetCurrentStopSequence())
			idx := -1
			if seq > 0 {
				for i := range schedule {
					if schedule[i].Sequence == seq {
						idx = i
						break
					}
				}
			}
			if idx < 0 {
				for i := range schedule {
					if schedule[i].StopID == stopID {
						idx = i
						break
					}
				}
			}

			ts := int64(veh.GetTimestamp())
			if ts == 0 {
				ts = now.Unix()
			}
			delay := 0
			if idx >= 0 && idx < len(schedule) {
				scheduled := g.ServiceMidnight(date).Unix() + int64(schedule[idx].Arrival)
				if p, ok := predictions[tripID][schedule[idx].StopID]; ok {
					predicted := p.Departure
					if predicted == 0 {
						predicted = p.Arrival
					}
					delay = int(predicted - scheduled)
				} else {
					delay = int(ts - scheduled)
				}
				if delay > 7200 || delay < -7200 {
					delay = 0
				}
			}

			stopName := ""
			if stop := g.Stops[stopID]; stop != nil {
				stopName = stop.Name
			}

			vehicleID := veh.GetVehicle().GetId()
			if vehicleID == "" {
				vehicleID = veh.GetTrip().GetTripId()
			}
			occupancy := ""
			if veh.OccupancyStatus != nil {
				occupancy = veh.GetOccupancyStatus().String()
			}
			startTime := veh.GetTrip().GetStartTime()
			if startTime == "" && len(schedule) > 0 {
				startTime = server.GTFSSeconds(schedule[0].Departure)
			}

			vehicles = append(vehicles, &server.Vehicle{
				EntityID:            entity.GetId(),
				VehicleID:           vehicleID,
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
				StartTime:           startTime,
				StartDate:           date,
				Lat:                 lat,
				Lon:                 lon,
				Bearing:             bearing,
				Speed:               speed,
				Timestamp:           ts,
				StopID:              stopID,
				StopName:            stopName,
				CurrentStopSequence: seq,
				Occupancy:           occupancy,
			})
		}
	}
	return vehicles, predictions
}

func stopDelay(stu *gtfs.TripUpdate_StopTimeUpdate) (int32, bool) {
	if d := stu.GetDeparture(); d != nil && d.Delay != nil {
		return d.GetDelay(), true
	}
	if a := stu.GetArrival(); a != nil && a.Delay != nil {
		return a.GetDelay(), true
	}
	return 0, false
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
