package server

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/graphql-go/graphql"
)

var regionArg = graphql.FieldConfigArgument{
	"region": &graphql.ArgumentConfig{Type: graphql.String},
}

var agencyType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Agency",
	Fields: graphql.Fields{
		"agency_id":       &graphql.Field{Type: graphql.String},
		"agency_name":     &graphql.Field{Type: graphql.String},
		"agency_url":      &graphql.Field{Type: graphql.String},
		"agency_timezone": &graphql.Field{Type: graphql.String},
		"agency_lang":     &graphql.Field{Type: graphql.String},
		"agency_phone":    &graphql.Field{Type: graphql.String},
		"agency_fare_url": &graphql.Field{Type: graphql.String},
		"agency_email":    &graphql.Field{Type: graphql.String},
	},
})

var routeType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Route",
	Fields: graphql.Fields{
		"route_id":         &graphql.Field{Type: graphql.String},
		"agency_id":        &graphql.Field{Type: graphql.String},
		"route_short_name": &graphql.Field{Type: graphql.String},
		"route_long_name":  &graphql.Field{Type: graphql.String},
		"route_type":       &graphql.Field{Type: graphql.String},
		"route_color":      &graphql.Field{Type: graphql.String},
		"route_text_color": &graphql.Field{Type: graphql.String},
		"route_url":        &graphql.Field{Type: graphql.String},
		"route_desc":       &graphql.Field{Type: graphql.String},
	},
})

var stopType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Stop",
	Fields: graphql.Fields{
		"stop_id":   &graphql.Field{Type: graphql.String},
		"stop_name": &graphql.Field{Type: graphql.String},
		"stop_lat":  &graphql.Field{Type: graphql.String},
		"stop_lon":  &graphql.Field{Type: graphql.String},
	},
})

var stopGroupType = graphql.NewObject(graphql.ObjectConfig{
	Name: "StopGroup",
	Fields: graphql.Fields{
		"group_id":   &graphql.Field{Type: graphql.String},
		"group_name": &graphql.Field{Type: graphql.String},
		"stop_lat":   &graphql.Field{Type: graphql.Float},
		"stop_lon":   &graphql.Field{Type: graphql.Float},
		"route_id":   &graphql.Field{Type: graphql.String},
	},
})

var windowType = graphql.NewObject(graphql.ObjectConfig{
	Name: "TimeWindow",
	Fields: graphql.Fields{
		"at":     &graphql.Field{Type: graphql.Int},
		"source": &graphql.Field{Type: graphql.String},
		"agency": &graphql.Field{Type: graphql.Int},
	},
})

var holdType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Hold",
	Fields: graphql.Fields{
		"stop":    &graphql.Field{Type: graphql.Boolean},
		"release": &graphql.Field{Type: graphql.Int},
	},
})

var arrivalDepartureType = graphql.NewObject(graphql.ObjectConfig{
	Name: "ActualTimes",
	Fields: graphql.Fields{
		"arrival":   &graphql.Field{Type: graphql.Int},
		"departure": &graphql.Field{Type: graphql.Int},
	},
})

var departureType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Departure",
	Fields: graphql.Fields{
		"trip_id":             &graphql.Field{Type: graphql.String},
		"route_id":            &graphql.Field{Type: graphql.String},
		"route_short_name":    &graphql.Field{Type: graphql.String},
		"trip_headsign":       &graphql.Field{Type: graphql.String},
		"direction_id":        &graphql.Field{Type: graphql.String},
		"arrival_time":        &graphql.Field{Type: graphql.String},
		"departure_time":      &graphql.Field{Type: graphql.String},
		"departure_timestamp": &graphql.Field{Type: graphql.Int},
		"arrival_timestamp":   &graphql.Field{Type: graphql.Int},
		"realtime":            &graphql.Field{Type: graphql.Boolean},
		"estimated":           &graphql.Field{Type: graphql.Boolean},
		"estimate_reason":     &graphql.Field{Type: graphql.String},
		"is_last_stop":        &graphql.Field{Type: graphql.Boolean},
		"held":                &graphql.Field{Type: graphql.Boolean},
		"hold":                &graphql.Field{Type: holdType},
		"arrival":             &graphql.Field{Type: windowType},
		"departure":           &graphql.Field{Type: windowType},
	},
})

var stopDetailType = graphql.NewObject(graphql.ObjectConfig{
	Name: "StopDetail",
	Fields: graphql.Fields{
		"stop_id":    &graphql.Field{Type: graphql.String},
		"stop_name":  &graphql.Field{Type: graphql.String},
		"stop_lat":   &graphql.Field{Type: graphql.String},
		"stop_lon":   &graphql.Field{Type: graphql.String},
		"departures": &graphql.Field{Type: graphql.NewList(departureType)},
	},
})

var stopTimeType = graphql.NewObject(graphql.ObjectConfig{
	Name: "StopTime",
	Fields: graphql.Fields{
		"stop_id":        &graphql.Field{Type: graphql.String},
		"stop_sequence":  &graphql.Field{Type: graphql.Int},
		"arrival_time":   &graphql.Field{Type: graphql.String},
		"departure_time": &graphql.Field{Type: graphql.String},
		"stop_name":      &graphql.Field{Type: graphql.String},
		"stop_lat":       &graphql.Field{Type: graphql.String},
		"stop_lon":       &graphql.Field{Type: graphql.String},
		"timepoint":      &graphql.Field{Type: graphql.Boolean},
	},
})

var tripDetailType = graphql.NewObject(graphql.ObjectConfig{
	Name: "TripDetail",
	Fields: graphql.Fields{
		"trip_id":         &graphql.Field{Type: graphql.String},
		"route_id":        &graphql.Field{Type: graphql.String},
		"service_id":      &graphql.Field{Type: graphql.String},
		"trip_headsign":   &graphql.Field{Type: graphql.String},
		"direction_id":    &graphql.Field{Type: graphql.String},
		"shape_id":        &graphql.Field{Type: graphql.String},
		"block_id":        &graphql.Field{Type: graphql.String},
		"trip_short_name": &graphql.Field{Type: graphql.String},
		"shape":           &graphql.Field{Type: graphql.NewList(graphql.NewList(graphql.Float))},
		"schedule":        &graphql.Field{Type: graphql.NewList(stopTimeType)},
	},
})

var positionType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Position",
	Fields: graphql.Fields{
		"latitude":  &graphql.Field{Type: graphql.Float},
		"longitude": &graphql.Field{Type: graphql.Float},
		"bearing":   &graphql.Field{Type: graphql.Float},
		"speed":     &graphql.Field{Type: graphql.Float},
	},
})

var vehicleDescriptorType = graphql.NewObject(graphql.ObjectConfig{
	Name: "VehicleDescriptor",
	Fields: graphql.Fields{
		"id":    &graphql.Field{Type: graphql.String},
		"label": &graphql.Field{Type: graphql.String},
	},
})

var tripDataType = graphql.NewObject(graphql.ObjectConfig{
	Name: "TripData",
	Fields: graphql.Fields{
		"tripId":               &graphql.Field{Type: graphql.String},
		"routeId":              &graphql.Field{Type: graphql.String},
		"directionId":          &graphql.Field{Type: graphql.Int},
		"delay":                &graphql.Field{Type: graphql.Int},
		"startTime":            &graphql.Field{Type: graphql.String},
		"startDate":            &graphql.Field{Type: graphql.String},
		"scheduleRelationship": &graphql.Field{Type: graphql.String},
		"tripInfoFound":        &graphql.Field{Type: graphql.Boolean},
		"tripHeadsign":         &graphql.Field{Type: graphql.String},
		"serviceId":            &graphql.Field{Type: graphql.String},
		"shapeId":              &graphql.Field{Type: graphql.String},
		"blockId":              &graphql.Field{Type: graphql.String},
		"tripShortName":        &graphql.Field{Type: graphql.String},
	},
})

var vehicleDataType = graphql.NewObject(graphql.ObjectConfig{
	Name: "VehicleData",
	Fields: graphql.Fields{
		"trip": &graphql.Field{
			Type: tripDataType,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return p.Source.(map[string]interface{})["trip"], nil
			},
		},
		"position": &graphql.Field{
			Type: positionType,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return p.Source.(map[string]interface{})["position"], nil
			},
		},
		"timestamp":           &graphql.Field{Type: graphql.Int},
		"stopId":              &graphql.Field{Type: graphql.String},
		"currentStopSequence": &graphql.Field{Type: graphql.Int},
		"occupancyStatus":     &graphql.Field{Type: graphql.String},
		"stopName":            &graphql.Field{Type: graphql.String},
		"scheduled":           &graphql.Field{Type: graphql.Boolean},
		"vehicle": &graphql.Field{
			Type: vehicleDescriptorType,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return p.Source.(map[string]interface{})["vehicle"], nil
			},
		},
		"vehicleYear":       &graphql.Field{Type: graphql.Int},
		"vehicleMake":       &graphql.Field{Type: graphql.String},
		"vehicleModel":      &graphql.Field{Type: graphql.String},
		"vehicleFuel":       &graphql.Field{Type: graphql.String},
		"vehicleLength":     &graphql.Field{Type: graphql.Int},
		"vehicleCars":       &graphql.Field{Type: graphql.Int},
		"vehicleCarNumbers": &graphql.Field{Type: graphql.NewList(graphql.String)},
		"vehicleIconCode":   &graphql.Field{Type: graphql.String},
		"routeShortName":    &graphql.Field{Type: graphql.String},
	},
})

var entityType = graphql.NewObject(graphql.ObjectConfig{
	Name: "Entity",
	Fields: graphql.Fields{
		"id": &graphql.Field{Type: graphql.String},
		"vehicle": &graphql.Field{
			Type: vehicleDataType,
			Resolve: func(p graphql.ResolveParams) (interface{}, error) {
				return p.Source.(map[string]interface{})["vehicle"], nil
			},
		},
	},
})

var vehicleFeedDataType = graphql.NewObject(graphql.ObjectConfig{
	Name: "VehicleFeedData",
	Fields: graphql.Fields{
		"entity": &graphql.Field{Type: graphql.NewList(entityType)},
	},
})

var vehicleFeedEnvelopeType = graphql.NewObject(graphql.ObjectConfig{
	Name: "VehicleFeedEnvelope",
	Fields: graphql.Fields{
		"fetchedAt": &graphql.Field{Type: graphql.String},
		"data":      &graphql.Field{Type: vehicleFeedDataType},
	},
})

var predictionType = graphql.NewObject(graphql.ObjectConfig{
	Name: "TripPrediction",
	Fields: graphql.Fields{
		"stop_sequence":       &graphql.Field{Type: graphql.Int},
		"stop_id":             &graphql.Field{Type: graphql.String},
		"arrival_timestamp":   &graphql.Field{Type: graphql.Int},
		"departure_timestamp": &graphql.Field{Type: graphql.Int},
		"passed":              &graphql.Field{Type: graphql.Boolean},
		"held":                &graphql.Field{Type: graphql.Boolean},
		"estimated":           &graphql.Field{Type: graphql.Boolean},
		"actual":              &graphql.Field{Type: arrivalDepartureType},
		"last_predicted":      &graphql.Field{Type: arrivalDepartureType},
		"hold":                &graphql.Field{Type: holdType},
		"arrival":             &graphql.Field{Type: windowType},
		"departure":           &graphql.Field{Type: windowType},
	},
})

var gqlSchema graphql.Schema

func init() {
	q := graphql.NewObject(graphql.ObjectConfig{
		Name: "Query",
		Fields: graphql.Fields{
			"agencies":   &graphql.Field{Type: graphql.NewList(agencyType), Args: regionArg, Resolve: resolveAgencies},
			"routes":     &graphql.Field{Type: graphql.NewList(routeType), Args: regionArg, Resolve: resolveRoutes},
			"stops":      &graphql.Field{Type: graphql.NewList(stopType), Args: regionArg, Resolve: resolveStops},
			"stopGroups": &graphql.Field{Type: graphql.NewList(stopGroupType), Args: regionArg, Resolve: resolveStopGroups},
			"stop": &graphql.Field{
				Type: stopDetailType,
				Args: graphql.FieldConfigArgument{
					"stopId": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					"region": &graphql.ArgumentConfig{Type: graphql.String},
					"limit":  &graphql.ArgumentConfig{Type: graphql.Int},
					"after":  &graphql.ArgumentConfig{Type: graphql.Int},
				},
				Resolve: resolveStop,
			},
			"vehicleFeed": &graphql.Field{Type: vehicleFeedEnvelopeType, Args: regionArg, Resolve: resolveVehicleFeed},
			"tripDetail": &graphql.Field{
				Type: tripDetailType,
				Args: graphql.FieldConfigArgument{
					"tripId": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					"region": &graphql.ArgumentConfig{Type: graphql.String},
				},
				Resolve: resolveTripDetail,
			},
			"tripPredictions": &graphql.Field{
				Type: graphql.NewList(predictionType),
				Args: graphql.FieldConfigArgument{
					"tripId":        &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					"includePassed": &graphql.ArgumentConfig{Type: graphql.Boolean},
				},
				Resolve: resolveTripPredictions,
			},
			"shape": &graphql.Field{
				Type: graphql.NewList(graphql.NewList(graphql.Float)),
				Args: graphql.FieldConfigArgument{
					"shapeId": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
					"region":  &graphql.ArgumentConfig{Type: graphql.String},
				},
				Resolve: resolveShape,
			},
		},
	})

	var err error
	gqlSchema, err = graphql.NewSchema(graphql.SchemaConfig{Query: q})
	if err != nil {
		log.Fatalf("graphql schema: %v", err)
	}
}

func (a *App) handleGraphQL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"POST only"}`, http.StatusMethodNotAllowed)
		return
	}
	var params struct {
		Query         string                 `json:"query"`
		OperationName string                 `json:"operationName"`
		Variables     map[string]interface{} `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	result := graphql.Do(graphql.Params{
		Schema:         gqlSchema,
		RequestString:  params.Query,
		VariableValues: params.Variables,
		OperationName:  params.OperationName,
	})
	w.Header().Set("Content-Type", "application/json")
	if len(result.Errors) > 0 {
		w.WriteHeader(http.StatusBadRequest)
	}
	json.NewEncoder(w).Encode(result)
}

func resolveAgencies(p graphql.ResolveParams) (interface{}, error) {
	out := []interface{}{}
	for _, rt := range currentApp.runtimesSnapshot() {
		row := map[string]interface{}{
			"agency_id":   rt.Agency.ID(),
			"agency_name": rt.Agency.Name(),
		}
		if len(rt.GTFS.Agencies) > 0 {
			a := rt.GTFS.Agencies[0]
			row["agency_url"] = a.URL
			row["agency_timezone"] = a.Timezone
			row["agency_lang"] = a.Lang
			row["agency_phone"] = a.Phone
		}
		out = append(out, row)
	}
	return out, nil
}

func resolveRoutes(p graphql.ResolveParams) (interface{}, error) {
	out := []interface{}{}
	for _, rt := range currentApp.runtimesSnapshot() {
		for _, route := range rt.GTFS.Routes {
			out = append(out, map[string]interface{}{
				"route_id":         rt.GTFS.Prefixed(route.ID),
				"agency_id":        rt.Agency.ID(),
				"route_short_name": route.ShortName,
				"route_long_name":  route.LongName,
				"route_type":       route.Type,
				"route_color":      route.Color,
				"route_text_color": route.TextColor,
				"route_url":        route.URL,
				"route_desc":       route.Desc,
			})
		}
	}
	return out, nil
}

func resolveStops(p graphql.ResolveParams) (interface{}, error) {
	out := []interface{}{}
	for _, rt := range currentApp.runtimesSnapshot() {
		for _, stop := range rt.GTFS.Stops {
			out = append(out, map[string]interface{}{
				"stop_id":   rt.GTFS.Prefixed(stop.ID),
				"stop_name": stop.Name,
				"stop_lat":  strconv.FormatFloat(stop.Lat, 'f', -1, 64),
				"stop_lon":  strconv.FormatFloat(stop.Lon, 'f', -1, 64),
			})
		}
	}
	return out, nil
}

func resolveStopGroups(p graphql.ResolveParams) (interface{}, error) {
	out := []interface{}{}
	for _, rt := range currentApp.runtimesSnapshot() {
		for _, group := range rt.GTFS.Groups {
			routeID := ""
			if len(group.Routes) > 0 {
				routeID = rt.GTFS.Prefixed(group.Routes[0])
			}
			out = append(out, map[string]interface{}{
				"group_id":   rt.GTFS.Prefixed(group.ID),
				"group_name": group.Name,
				"stop_lat":   group.Lat,
				"stop_lon":   group.Lon,
				"route_id":   routeID,
			})
		}
	}
	return out, nil
}

// splitAgencyID splits an "AGENCY:id" stop id. Stop ids are only unique within
// one feed, so stopGroups hands them out prefixed and stop() uses the prefix to
// pick the right feed when two agencies both have stop "135".
func splitAgencyID(id string, agencyIDs []string) (agency, raw string) {
	for _, a := range agencyIDs {
		if strings.HasPrefix(id, a+":") {
			return a, strings.TrimPrefix(id, a+":")
		}
	}
	return "", id
}

func resolveStop(p graphql.ResolveParams) (interface{}, error) {
	stopID, _ := p.Args["stopId"].(string)
	if stopID == "" {
		return nil, nil
	}
	limit := 30
	if v, ok := p.Args["limit"].(int); ok && v > 0 {
		limit = v
	}
	var after int64
	if v, ok := p.Args["after"].(int); ok {
		after = int64(v)
	}
	runtimes := currentApp.runtimesSnapshot()
	agencyIDs := make([]string, len(runtimes))
	for i, rt := range runtimes {
		agencyIDs[i] = rt.Agency.ID()
	}
	wantAgency, id := splitAgencyID(stopID, agencyIDs)
	for _, rt := range runtimes {
		if wantAgency != "" && rt.Agency.ID() != wantAgency {
			continue
		}
		group := rt.GTFS.GroupFor(id)
		if group == nil {
			if stop, ok := rt.GTFS.Stops[id]; ok {
				group = &StopGroup{ID: stop.ID, Name: stop.Name, Lat: stop.Lat, Lon: stop.Lon, Members: []string{stop.ID}}
			}
		}
		if group == nil {
			continue
		}
		return map[string]interface{}{
			"stop_id":    rt.GTFS.Prefixed(group.ID),
			"stop_name":  group.Name,
			"stop_lat":   strconv.FormatFloat(group.Lat, 'f', -1, 64),
			"stop_lon":   strconv.FormatFloat(group.Lon, 'f', -1, 64),
			"departures": departureMaps(rt.GTFS.Departures(group, limit, after, rt.Feed)),
		}, nil
	}
	return nil, nil
}

func departureMaps(rows []Departure) []interface{} {
	out := make([]interface{}, 0, len(rows))
	for _, d := range rows {
		out = append(out, map[string]interface{}{
			"trip_id":             d.TripID,
			"route_id":            d.RouteID,
			"route_short_name":    d.RouteShortName,
			"trip_headsign":       d.Headsign,
			"direction_id":        d.DirectionID,
			"arrival_time":        d.ArrivalTime,
			"departure_time":      d.DepartureTime,
			"departure_timestamp": int(d.DepartureTimestamp),
			"arrival_timestamp":   int(d.ArrivalTimestamp),
			"realtime":            d.Realtime,
			"estimated":           d.Realtime,
			"is_last_stop":        d.IsLastStop,
			"held":                false,
		})
	}
	return out
}

func resolveVehicleFeed(p graphql.ResolveParams) (interface{}, error) {
	runtimes := currentApp.runtimesSnapshot()
	entities := []interface{}{}
	var fetched time.Time
	for _, rt := range runtimes {
		vehicles, _, at := rt.Feed.Snapshot()
		if at.After(fetched) {
			fetched = at
		}
		for _, v := range vehicles {
			trip := map[string]interface{}{
				"tripId":               v.TripID,
				"routeId":              rt.GTFS.Prefixed(v.RouteID),
				"directionId":          v.DirectionID,
				"delay":                v.Delay,
				"startTime":            v.StartTime,
				"startDate":            v.StartDate,
				"scheduleRelationship": "SCHEDULED",
				"tripInfoFound":        true,
				"tripHeadsign":         v.Headsign,
				"serviceId":            v.ServiceID,
				"shapeId":              v.ShapeID,
				"blockId":              v.BlockID,
				"tripShortName":        v.TripShortName,
			}
			position := map[string]interface{}{
				"latitude":  v.Lat,
				"longitude": v.Lon,
			}
			if v.Bearing != nil {
				position["bearing"] = *v.Bearing
			}
			if v.Speed != nil {
				position["speed"] = *v.Speed
			}
			entities = append(entities, map[string]interface{}{
				"id": v.EntityID,
				"vehicle": map[string]interface{}{
					"trip":                trip,
					"position":            position,
					"timestamp":           int(v.Timestamp),
					"stopId":              v.StopID,
					"currentStopSequence": v.CurrentStopSequence,
					"occupancyStatus":     v.Occupancy,
					"stopName":            v.StopName,
					"scheduled":           false,
					"vehicle": map[string]interface{}{
						"id":    v.VehicleID,
						"label": v.VehicleID,
					},
					"vehicleCars":       0,
					"vehicleCarNumbers": []string{},
					"routeShortName":    v.RouteShortName,
				},
			})
		}
	}
	if fetched.IsZero() {
		fetched = time.Now()
	}
	return map[string]interface{}{
		"fetchedAt": fetched.UTC().Format(time.RFC3339Nano),
		"data": map[string]interface{}{
			"entity": entities,
		},
	}, nil
}

func resolveTripDetail(p graphql.ResolveParams) (interface{}, error) {
	tripID, _ := p.Args["tripId"].(string)
	if tripID == "" {
		return nil, nil
	}
	for _, rt := range currentApp.runtimesSnapshot() {
		g := rt.GTFS
		id := tripID
		if _, ok := g.Trips[id]; !ok {
			id = g.MatchTrip(tripID, time.Now().In(g.Location).Format("20060102"))
		}
		trip := g.Trips[id]
		if trip == nil {
			continue
		}
		schedule := make([]interface{}, 0, len(g.StopTimes[id]))
		for _, st := range g.StopTimes[id] {
			stop := g.Stops[st.StopID]
			row := map[string]interface{}{
				"stop_id":        st.StopID,
				"stop_sequence":  st.Sequence,
				"arrival_time":   GTFSSeconds(st.Arrival),
				"departure_time": GTFSSeconds(st.Departure),
				"timepoint":      false,
			}
			if stop != nil {
				row["stop_name"] = stop.Name
				row["stop_lat"] = strconv.FormatFloat(stop.Lat, 'f', -1, 64)
				row["stop_lon"] = strconv.FormatFloat(stop.Lon, 'f', -1, 64)
			}
			schedule = append(schedule, row)
		}
		shapeID := g.ShapeForTrip(trip)
		shape := make([][]float64, 0, len(g.Shapes[shapeID]))
		for _, pt := range g.Shapes[shapeID] {
			shape = append(shape, []float64{pt.Lat, pt.Lon})
		}
		return map[string]interface{}{
			"trip_id":         trip.ID,
			"route_id":        g.Prefixed(trip.RouteID),
			"service_id":      trip.ServiceID,
			"trip_headsign":   trip.Headsign,
			"direction_id":    trip.DirectionID,
			"shape_id":        shapeID,
			"block_id":        trip.BlockID,
			"trip_short_name": trip.ShortName,
			"shape":           shape,
			"schedule":        schedule,
		}, nil
	}
	return nil, nil
}

func resolveTripPredictions(p graphql.ResolveParams) (interface{}, error) {
	tripID, _ := p.Args["tripId"].(string)
	includePassed, _ := p.Args["includePassed"].(bool)
	for _, rt := range currentApp.runtimesSnapshot() {
		g := rt.GTFS
		id := tripID
		if _, ok := g.Trips[id]; !ok {
			id = g.MatchTrip(tripID, time.Now().In(g.Location).Format("20060102"))
		}
		if _, ok := g.Trips[id]; !ok {
			continue
		}
		now := time.Now().Unix()
		rows := g.PredictionsFor(id, rt.Feed, includePassed)
		out := make([]interface{}, 0, len(rows))
		for _, pr := range rows {
			out = append(out, map[string]interface{}{
				"stop_sequence":       pr.Sequence,
				"stop_id":             pr.StopID,
				"arrival_timestamp":   int(pr.Arrival),
				"departure_timestamp": int(pr.Departure),
				"passed":              pr.Departure < now,
				"held":                false,
				"estimated":           true,
			})
		}
		return out, nil
	}
	return []interface{}{}, nil
}

func resolveShape(p graphql.ResolveParams) (interface{}, error) {
	shapeID, _ := p.Args["shapeId"].(string)
	out := [][]float64{}
	if shapeID == "" {
		return out, nil
	}
	for _, rt := range currentApp.runtimesSnapshot() {
		if pts, ok := rt.GTFS.Shapes[shapeID]; ok {
			for _, pt := range pts {
				out = append(out, []float64{pt.Lat, pt.Lon})
			}
			return out, nil
		}
	}
	return out, nil
}
