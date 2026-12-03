package mta

import (
	"math"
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
			rtTrip := update.GetTrip().GetTripId()
			date := update.GetTrip().GetStartDate()
			if date == "" {
				date = now.In(g.Location).Format("20060102")
			}
			tripID := g.MatchTrip(rtTrip, date)
			if tripID == "" {
				continue
			}
			byStop := map[string]int{}
			for _, st := range g.StopTimes[tripID] {
				byStop[st.StopID] = st.Sequence
			}
			for _, stu := range update.GetStopTimeUpdate() {
				stopID := stu.GetStopId()
				if stopID == "" {
					continue
				}
				arrival := stu.GetArrival().GetTime()
				departure := stu.GetDeparture().GetTime()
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
					StopID: stopID, Sequence: byStop[stopID],
					Arrival: int64(arrival), Departure: int64(departure),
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
			rtTrip := veh.GetTrip().GetTripId()
			startDate := veh.GetTrip().GetStartDate()
			if startDate == "" {
				startDate = now.In(g.Location).Format("20060102")
			}
			tripID := g.MatchTrip(rtTrip, startDate)
			trip := g.Trips[tripID]
			if trip == nil {
				continue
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

			var lat, lon float64
			var bearing *float64
			stopName := ""
			if idx >= 0 && idx < len(schedule) {
				if stop := g.Stops[schedule[idx].StopID]; stop != nil {
					lat, lon, stopName = stop.Lat, stop.Lon, stop.Name
				}
				status := veh.GetCurrentStatus()
				if status == gtfs.VehiclePosition_IN_TRANSIT_TO && idx > 0 {
					prev := schedule[idx-1]
					next := schedule[idx]
					prevStop := g.Stops[prev.StopID]
					nextStop := g.Stops[next.StopID]
					if prevStop != nil && nextStop != nil {
						midnight := g.ServiceMidnight(startDate).Unix()
						prevAbs := midnight + int64(prev.Departure)
						nextAbs := midnight + int64(next.Arrival)
						ts := int64(veh.GetTimestamp())
						if ts == 0 {
							ts = now.Unix()
						}
						frac := 0.5
						if nextAbs > prevAbs {
							frac = float64(ts-prevAbs) / float64(nextAbs-prevAbs)
							frac = math.Max(0, math.Min(1, frac))
						}
						lat = prevStop.Lat + frac*(nextStop.Lat-prevStop.Lat)
						lon = prevStop.Lon + frac*(nextStop.Lon-prevStop.Lon)
						b := bearingDeg(prevStop.Lat, prevStop.Lon, nextStop.Lat, nextStop.Lon)
						bearing = &b
					}
				}
			}
			if lat == 0 && lon == 0 {
				continue
			}

			delay := 0
			if idx >= 0 && idx < len(schedule) {
				scheduled := g.ServiceMidnight(startDate).Unix() + int64(schedule[idx].Arrival)
				if p, ok := predictions[tripID][schedule[idx].StopID]; ok {
					predicted := p.Departure
					if predicted == 0 {
						predicted = p.Arrival
					}
					delay = int(predicted - scheduled)
				} else if ts := int64(veh.GetTimestamp()); ts > 0 {
					delay = int(ts - scheduled)
				}
				if delay > 7200 || delay < -7200 {
					delay = 0
				}
			}

			vehicleID := veh.GetVehicle().GetId()
			if vehicleID == "" {
				vehicleID = rtTrip
			}
			occupancy := ""
			if veh.OccupancyStatus != nil {
				occupancy = veh.GetOccupancyStatus().String()
			}
			startTime := ""
			if len(schedule) > 0 {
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
				StartDate:           startDate,
				Lat:                 lat,
				Lon:                 lon,
				Bearing:             bearing,
				Timestamp:           int64(veh.GetTimestamp()),
				StopID:              stopID,
				StopName:            stopName,
				CurrentStopSequence: seq,
				Occupancy:           occupancy,
			})
		}
	}
	return vehicles, predictions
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

func bearingDeg(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	dLon := (lon2 - lon1) * rad
	y := math.Sin(dLon) * math.Cos(lat2*rad)
	x := math.Cos(lat1*rad)*math.Sin(lat2*rad) - math.Sin(lat1*rad)*math.Cos(lat2*rad)*math.Cos(dLon)
	return math.Mod(math.Atan2(y, x)/rad+360, 360)
}
