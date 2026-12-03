package mta

import (
	"math"
	"time"

	gtfs "github.com/MobilityData/gtfs-realtime-bindings/golang/gtfs"

	"headways-server-template/server"
)

func process(g *server.GTFS, msgs []*gtfs.FeedMessage, now time.Time, match func(desc *gtfs.TripDescriptor, date string, stops []string) string) ([]*server.Vehicle, map[string]map[string]server.Prediction) {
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
			stops := make([]string, 0, len(update.GetStopTimeUpdate()))
			for _, stu := range update.GetStopTimeUpdate() {
				stops = append(stops, stu.GetStopId())
			}
			tripID := match(update.GetTrip(), date, stops)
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
			tripID := match(veh.GetTrip(), startDate, nil)
			trip := g.Trips[tripID]
			if trip == nil {
				continue
			}

			schedule := g.StopTimes[tripID]
			stopID := veh.GetStopId()
			seq := int(veh.GetCurrentStopSequence())
			ts := int64(veh.GetTimestamp())
			if ts == 0 {
				ts = now.Unix()
			}
			idx := -1
			derived := false
			if seq > 0 {
				for i := range schedule {
					if schedule[i].Sequence == seq {
						idx = i
						break
					}
				}
			}
			if idx < 0 && stopID != "" {
				for i := range schedule {
					if schedule[i].StopID == stopID {
						idx = i
						break
					}
				}
			}
			if idx < 0 {
				idx = currentIndex(g, schedule, predictions[tripID], startDate, ts)
				derived = true
				if idx >= 0 && idx < len(schedule) {
					stopID = schedule[idx].StopID
					seq = schedule[idx].Sequence
				}
			}

			var lat, lon float64
			var bearing, speed *float64
			stopName := ""
			midnight := g.ServiceMidnight(startDate).Unix()
			if idx >= 0 && idx < len(schedule) {
				if stop := g.Stops[schedule[idx].StopID]; stop != nil {
					lat, lon, stopName = stop.Lat, stop.Lon, stop.Name
				}
			}
			if pos := veh.GetPosition(); pos.GetLatitude() != 0 || pos.GetLongitude() != 0 {
				lat, lon = float64(pos.GetLatitude()), float64(pos.GetLongitude())
				if pos.Bearing != nil {
					b := float64(pos.GetBearing())
					bearing = &b
				}
				if pos.Speed != nil {
					s := float64(pos.GetSpeed())
					speed = &s
				}
			} else if derived && idx >= 0 && idx+1 < len(schedule) {
				prev, next := schedule[idx], schedule[idx+1]
				prevStop, nextStop := g.Stops[prev.StopID], g.Stops[next.StopID]
				if prevStop != nil && nextStop != nil {
					prevAbs := stopAbs(predictions[tripID], prev, midnight, true)
					nextAbs := stopAbs(predictions[tripID], next, midnight, false)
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
			} else if idx > 0 && veh.GetCurrentStatus() == gtfs.VehiclePosition_IN_TRANSIT_TO {
				prev := schedule[idx-1]
				next := schedule[idx]
				prevStop := g.Stops[prev.StopID]
				nextStop := g.Stops[next.StopID]
				if prevStop != nil && nextStop != nil {
					prevAbs := midnight + int64(prev.Departure)
					nextAbs := midnight + int64(next.Arrival)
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
			if lat == 0 && lon == 0 {
				continue
			}

			delay := 0
			if idx >= 0 && idx < len(schedule) {
				scheduled := midnight + int64(schedule[idx].Arrival)
				if p, ok := predictions[tripID][schedule[idx].StopID]; ok {
					predicted := p.Departure
					if predicted == 0 {
						predicted = p.Arrival
					}
					delay = int(predicted - scheduled)
				} else if ts > 0 {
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

// stopAbs returns the predicted or scheduled time for a stop.
func stopAbs(preds map[string]server.Prediction, st server.StopTime, midnight int64, departure bool) int64 {
	if p, ok := preds[st.StopID]; ok {
		t := p.Departure
		if !departure {
			t = p.Arrival
		}
		if t > 0 {
			return t
		}
	}
	if departure {
		if st.Departure >= 0 {
			return midnight + int64(st.Departure)
		}
		return midnight + int64(st.Arrival)
	}
	if st.Arrival >= 0 {
		return midnight + int64(st.Arrival)
	}
	return midnight + int64(st.Departure)
}

// currentIndex locates the last stop whose predicted departure has passed.
// Metro-North vehicle entities carry no stop or sequence, only a trip and time.
func currentIndex(g *server.GTFS, schedule []server.StopTime, preds map[string]server.Prediction, date string, ts int64) int {
	if len(schedule) == 0 {
		return -1
	}
	midnight := g.ServiceMidnight(date).Unix()
	idx := 0
	for i, st := range schedule {
		dep := midnight + int64(st.Departure)
		if st.Departure < 0 {
			dep = midnight + int64(st.Arrival)
		}
		if p, ok := preds[st.StopID]; ok {
			if p.Departure > 0 {
				dep = p.Departure
			} else if p.Arrival > 0 {
				dep = p.Arrival
			}
		}
		if dep <= ts {
			idx = i
		} else {
			break
		}
	}
	return idx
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
