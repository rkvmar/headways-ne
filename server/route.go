package server

import (
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Journey planning, after transit-api's predict/route: RAPTOR over every loaded agency's
// timetable, with walking access, changes and egress. Minimal by design: no live data, no
// reliability model, no bikes and no arrive-by. Answers are the timetable's fastest.

const (
	defaultWalkSpeed  = 1.33 // m/s
	minWalkSpeed      = 0.5
	maxWalkSpeed      = 3.0
	accessMeters      = 1600.0 // longest walk to the first stop or from the last
	accessStops       = 16
	walkLinkMeters    = 500.0 // longest straight-line walk between stops in a change
	stationLinkMeters = 1500.0
	walkDetour        = 1.3 // street metres per straight-line metre
	changePenalty     = 30  // seconds, for the change itself
	journeyRounds     = 6   // vehicles in one journey
	walkOnlyMeters    = 5000.0
	earthRadius       = 6371000.0
)

type journeyQuery struct {
	From, To  latLon
	At        int64
	WalkSpeed float64
}

type latLon struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

type journeyLeg struct {
	Kind       string `json:"kind"`
	Mode       string `json:"mode,omitempty"`
	From       latLon `json:"from"`
	To         latLon `json:"to"`
	Meters     int    `json:"meters,omitempty"`
	Seconds    int64  `json:"seconds"`
	TripID     string `json:"tripId,omitempty"`
	Agency     string `json:"agency,omitempty"`
	Route      string `json:"route,omitempty"`
	RouteName  string `json:"routeName,omitempty"`
	Headsign   string `json:"headsign,omitempty"`
	Board      string `json:"board,omitempty"`
	Alight     string `json:"alight,omitempty"`
	BoardName  string `json:"boardName,omitempty"`
	AlightName string `json:"alightName,omitempty"`
	Depart     int64  `json:"depart,omitempty"`
	Arrive     int64  `json:"arrive,omitempty"`
}

type journeyItinerary struct {
	Depart     int64        `json:"depart"`
	Arrive     int64        `json:"arrive"`
	Seconds    int64        `json:"seconds"`
	Transfers  int          `json:"transfers"`
	WalkMeters int          `json:"walkMeters"`
	Tags       []string     `json:"tags"`
	Legs       []journeyLeg `json:"legs"`
}

type journeyStats struct {
	Ms       int64 `json:"ms"`
	Patterns int   `json:"patterns"`
	Stops    int   `json:"stops"`
	Trips    int   `json:"trips"`
	Rounds   int   `json:"rounds"`
}

type journeyResult struct {
	From         latLon             `json:"from"`
	To           latLon             `json:"to"`
	At           int64              `json:"at"`
	JourneyLimit int64              `json:"journeyLimit"`
	WalkSpeed    float64            `json:"walkSpeed"`
	Routes       []journeyItinerary `json:"routes"`
	Stats        journeyStats       `json:"stats"`
}

type routeStop struct {
	id, name string // id is prefixed with the agency
	parent   string // agency + parent_station, for platform links
	lat, lon float64
	walks    []routeWalk
}

type routeWalk struct {
	to     int
	meters float32
}

type routeRun struct {
	tripID, agency, routeID, routeName, headsign string
	dep, arr                                     []int32
	mask                                         uint8
}

type routePattern struct {
	stops []int
	runs  []routeRun
	bases [3]int64
	days  [3][]int32
}

type routeNetwork struct {
	stops      []routeStop
	stopIndex  map[string]int
	patterns   []*routePattern
	stopRoutes [][]int
	tripCount  int
}

func (a *App) routeNetwork(at int64) *routeNetwork {
	day := time.Unix(at, 0).UTC().Format("20060102")
	rts := a.runtimesSnapshot()
	key := day
	for _, rt := range rts {
		key += "|" + rt.Agency.ID()
	}

	a.routeMu.Lock()
	defer a.routeMu.Unlock()
	if a.routeNet != nil && a.routeKey == key {
		return a.routeNet
	}
	a.routeNet = buildRouteNetwork(rts, at)
	a.routeKey = key
	return a.routeNet
}

func buildRouteNetwork(rts []*Runtime, at int64) *routeNetwork {
	n := &routeNetwork{stopIndex: map[string]int{}}

	for _, rt := range rts {
		g := rt.GTFS
		if g == nil || rt.Agency == nil {
			continue
		}
		prefix := rt.Agency.ID()
		if g.Location == nil {
			g.Location = time.UTC
		}
		local := time.Unix(at, 0).In(g.Location)
		dates := [3]string{
			local.AddDate(0, 0, -1).Format("20060102"),
			local.Format("20060102"),
			local.AddDate(0, 0, 1).Format("20060102"),
		}
		var bases [3]int64
		var active [3]map[string]bool
		for d := range dates {
			bases[d] = g.ServiceMidnight(dates[d]).Unix()
			active[d] = g.servicesOn(dates[d])
		}

		type group struct {
			stops []int
			runs  []routeRun
		}
		groups := map[string]*group{}
		for _, trip := range g.Trips {
			var mask uint8
			for d := range active {
				if active[d][trip.ServiceID] {
					mask |= 1 << d
				}
			}
			if mask == 0 {
				continue
			}
			sts := g.StopTimes[trip.ID]
			if len(sts) < 2 {
				continue
			}
			stops := make([]int, len(sts))
			key := make([]byte, 0, len(sts)*4)
			ok := true
			for i, st := range sts {
				idx, found := n.stop(prefix, g, st.StopID)
				if !found {
					ok = false
					break
				}
				stops[i] = idx
				key = strconv.AppendInt(key, int64(idx), 36)
				key = append(key, ',')
			}
			if !ok {
				continue
			}
			arr, dep, ok := runTimes(sts)
			if !ok {
				continue
			}
			grp := groups[string(key)]
			if grp == nil {
				grp = &group{stops: stops}
				groups[string(key)] = grp
			}
			route := g.Routes[trip.RouteID]
			name := route.ShortName
			if name == "" {
				name = route.LongName
			}
			grp.runs = append(grp.runs, routeRun{
				tripID: trip.ID, agency: prefix, routeID: prefixedID(prefix, trip.RouteID),
				routeName: name, headsign: trip.Headsign, dep: dep, arr: arr, mask: mask,
			})
		}
		for _, grp := range groups {
			n.addPattern(grp.stops, grp.runs, bases)
		}
	}

	n.stopRoutes = make([][]int, len(n.stops))
	for pi, p := range n.patterns {
		for _, stop := range p.stops {
			n.stopRoutes[stop] = append(n.stopRoutes[stop], pi)
		}
	}
	n.buildWalks()
	return n
}

func (n *routeNetwork) stop(prefix string, g *GTFS, id string) (int, bool) {
	key := prefix + "\x00" + id
	if idx, ok := n.stopIndex[key]; ok {
		return idx, true
	}
	s := g.Stops[id]
	if s == nil {
		return 0, false
	}
	parent := ""
	if s.Parent != "" {
		parent = prefix + "\x00" + s.Parent
	}
	idx := len(n.stops)
	n.stops = append(n.stops, routeStop{
		id: prefixedID(prefix, id), name: s.Name, parent: parent,
		lat: s.Lat, lon: s.Lon,
	})
	n.stopIndex[key] = idx
	return idx, true
}

// runTimes turns the timetable's seconds into a run's relative arrival and departure arrays.
// A missing time borrows its partner's, then the previous departure.
func runTimes(sts []StopTime) (arr, dep []int32, ok bool) {
	arr = make([]int32, len(sts))
	dep = make([]int32, len(sts))
	prev := int64(-1)
	for i, st := range sts {
		a, d := int64(st.Arrival), int64(st.Departure)
		if a < 0 {
			a = d
		}
		if d < 0 {
			d = a
		}
		if a < 0 {
			a = prev
		}
		if d < 0 {
			d = prev
		}
		if a < 0 || d < 0 {
			return nil, nil, false
		}
		arr[i], dep[i] = int32(a), int32(d)
		prev = d
	}
	return arr, dep, true
}

// addPattern groups runs by stop sequence and splits them so no run overtakes another, which is
// what lets the search binary-search each day's runs at every position.
func (n *routeNetwork) addPattern(stops []int, runs []routeRun, bases [3]int64) {
	sort.Slice(runs, func(i, j int) bool {
		if runs[i].dep[0] != runs[j].dep[0] {
			return runs[i].dep[0] < runs[j].dep[0]
		}
		return runs[i].arr[len(runs[i].arr)-1] < runs[j].arr[len(runs[j].arr)-1]
	})

	var group []routeRun
	flush := func() {
		if len(group) == 0 {
			return
		}
		p := &routePattern{stops: stops, runs: group, bases: bases}
		for i := range group {
			for d := 0; d < 3; d++ {
				if group[i].mask&(1<<d) != 0 {
					p.days[d] = append(p.days[d], int32(i))
				}
			}
		}
		n.patterns = append(n.patterns, p)
		n.tripCount += len(group)
		group = nil
	}
	for _, r := range runs {
		if len(group) > 0 && overtakes(group[len(group)-1], r) {
			flush()
		}
		group = append(group, r)
	}
	flush()
}

func overtakes(a, b routeRun) bool {
	for i := range a.dep {
		if b.dep[i] < a.dep[i] || b.arr[i] < a.arr[i] {
			return true
		}
	}
	return false
}

func (n *routeNetwork) buildWalks() {
	const cell = 0.01 // degrees; two cells cover every walk this graph allows
	grid := map[[2]int][]int{}
	at := func(lat, lon float64) [2]int {
		return [2]int{int(math.Floor(lat / cell)), int(math.Floor(lon / cell))}
	}
	for i := range n.stops {
		c := at(n.stops[i].lat, n.stops[i].lon)
		grid[c] = append(grid[c], i)
	}
	for i := range n.stops {
		a := &n.stops[i]
		c := at(a.lat, a.lon)
		for dx := -2; dx <= 2; dx++ {
			for dy := -2; dy <= 2; dy++ {
				for _, j := range grid[[2]int{c[0] + dx, c[1] + dy}] {
					if j <= i {
						continue
					}
					b := &n.stops[j]
					limit := walkLinkMeters
					if a.parent != "" && a.parent == b.parent {
						limit = stationLinkMeters
					}
					d := haversine(a.lat, a.lon, b.lat, b.lon)
					if d > limit {
						continue
					}
					meters := float32(d * walkDetour)
					a.walks = append(a.walks, routeWalk{to: j, meters: meters})
					b.walks = append(b.walks, routeWalk{to: i, meters: meters})
				}
			}
		}
	}
}

func (n *routeNetwork) plan(q journeyQuery) journeyResult {
	start := time.Now()
	speed := q.WalkSpeed
	if speed <= 0 || math.IsNaN(speed) {
		speed = defaultWalkSpeed
	}
	speed = math.Max(minWalkSpeed, math.Min(maxWalkSpeed, speed))

	res := journeyResult{
		From: q.From, To: q.To, At: q.At, JourneyLimit: 1, WalkSpeed: speed,
		Routes: []journeyItinerary{},
		Stats:  journeyStats{Patterns: len(n.patterns), Stops: len(n.stops), Trips: n.tripCount},
	}
	if q.At <= 0 {
		q.At = time.Now().Unix()
	}
	res.At = q.At

	directMeters := haversine(q.From.Lat, q.From.Lon, q.To.Lat, q.To.Lon) * walkDetour
	walkArrive := q.At + walkSeconds(directMeters, speed)
	walkOnly := directMeters <= walkOnlyMeters

	fromStops := n.nearby(q.From, accessMeters, accessStops)
	toStops := n.nearby(q.To, accessMeters, accessStops)
	if len(fromStops) == 0 || len(toStops) == 0 {
		if walkOnly {
			res.Routes = []journeyItinerary{n.walkOnly(q.From, q.To, directMeters, speed, q.At)}
		}
		res.Stats.Ms = time.Since(start).Milliseconds()
		return res
	}

	best := make([]*routeLabel, len(n.stops))
	marked := make([]int, 0, len(fromStops))
	for _, a := range fromStops {
		lbl := &routeLabel{at: q.At + walkSeconds(a.meters, speed), stop: a.idx, kind: labelAccess, meters: a.meters}
		if best[a.idx] == nil || lbl.at < best[a.idx].at {
			best[a.idx] = lbl
			marked = append(marked, a.idx)
		}
	}

	rounds := 0
	for round := 0; round < journeyRounds && len(marked) > 0; round++ {
		rounds = round + 1
		startBest := make([]*routeLabel, len(n.stops))
		for _, s := range marked {
			startBest[s] = best[s]
		}

		touched := map[int]struct{}{}
		for _, s := range marked {
			for _, pi := range n.stopRoutes[s] {
				touched[pi] = struct{}{}
			}
		}

		improved := make([]int, 0, len(marked))
		for pi := range touched {
			p := n.patterns[pi]
			var cur *boarding
			for pos, stop := range p.stops {
				if lbl := startBest[stop]; lbl != nil {
					if run, day, ok := p.earliest(pos, lbl.at); ok {
						dep := p.bases[day] + int64(p.runs[run].dep[pos])
						if cur == nil || dep < cur.depart {
							cur = &boarding{run: run, day: day, depart: dep, parent: lbl, board: pos}
						}
					}
				}
				if cur == nil || pos <= cur.board {
					continue
				}
				arr := p.bases[cur.day] + int64(p.runs[cur.run].arr[pos])
				if best[stop] == nil || arr < best[stop].at {
					best[stop] = &routeLabel{
						at: arr, parent: cur.parent, stop: stop, kind: labelRide,
						pattern: pi, day: cur.day, run: cur.run, board: cur.board, alight: pos,
					}
					improved = append(improved, stop)
				}
			}
		}

		for i := 0; i < len(improved); i++ {
			s := improved[i]
			for _, w := range n.stops[s].walks {
				arr := best[s].at + walkSeconds(float64(w.meters), speed) + changePenalty
				if best[w.to] == nil || arr < best[w.to].at {
					best[w.to] = &routeLabel{
						at: arr, parent: best[s], stop: w.to, kind: labelWalk, meters: float64(w.meters),
					}
					improved = append(improved, w.to)
				}
			}
		}

		marked = marked[:0]
		seen := make(map[int]bool, len(improved))
		for _, s := range improved {
			if !seen[s] {
				seen[s] = true
				marked = append(marked, s)
			}
		}
	}

	// The fastest way is the ride plan or a straight walk, whichever arrives sooner.
	var dest *routeLabel
	var arrive int64 = math.MaxInt64
	var egressMeters float64
	for _, e := range toStops {
		if best[e.idx] == nil {
			continue
		}
		at := best[e.idx].at + walkSeconds(e.meters, speed)
		if at < arrive {
			arrive, dest, egressMeters = at, best[e.idx], e.meters
		}
	}
	if dest != nil {
		res.Routes = append(res.Routes, n.itinerary(dest, q.From, q.To, egressMeters, speed, q.At, arrive))
	}

	if walkOnly && (dest == nil || walkArrive < arrive) {
		res.Routes = []journeyItinerary{n.walkOnly(q.From, q.To, directMeters, speed, q.At)}
	}

	res.Stats.Rounds = rounds
	res.Stats.Ms = time.Since(start).Milliseconds()
	return res
}

func (n *routeNetwork) itinerary(last *routeLabel, from, to latLon, egressMeters, speed float64, at, arrive int64) journeyItinerary {
	var legs []journeyLeg
	for lbl := last; lbl != nil; {
		switch lbl.kind {
		case labelRide:
			p := n.patterns[lbl.pattern]
			run := p.runs[lbl.run]
			board := n.stops[p.stops[lbl.board]]
			alight := n.stops[p.stops[lbl.alight]]
			depart := p.bases[lbl.day] + int64(run.dep[lbl.board])
			rideArrive := p.bases[lbl.day] + int64(run.arr[lbl.alight])
			legs = append(legs, journeyLeg{
				Kind: "ride", From: latLon{board.lat, board.lon}, To: latLon{alight.lat, alight.lon},
				Seconds: rideArrive - depart, TripID: prefixedID(run.agency, run.tripID), Agency: run.agency,
				Route: run.routeID, RouteName: run.routeName, Headsign: run.headsign,
				Board: board.id, Alight: alight.id, BoardName: board.name, AlightName: alight.name,
				Depart: depart, Arrive: rideArrive,
			})
			lbl = lbl.parent
		case labelWalk:
			source, target := n.stops[lbl.parent.stop], n.stops[lbl.stop]
			legs = append(legs, journeyLeg{
				Kind: "walk", Mode: "walk", From: latLon{source.lat, source.lon}, To: latLon{target.lat, target.lon},
				Meters: int(lbl.meters), Seconds: walkSeconds(lbl.meters, speed),
			})
			lbl = lbl.parent
		default:
			if lbl.meters >= 1 {
				target := n.stops[lbl.stop]
				legs = append(legs, journeyLeg{
					Kind: "walk", Mode: "walk", From: from, To: latLon{target.lat, target.lon},
					Meters: int(lbl.meters), Seconds: walkSeconds(lbl.meters, speed),
				})
			}
			lbl = nil
		}
	}
	legs = reverseLegs(legs)

	if egressMeters >= 1 {
		target := n.stops[last.stop]
		legs = append(legs, journeyLeg{
			Kind: "walk", Mode: "walk", From: latLon{target.lat, target.lon}, To: to,
			Meters: int(egressMeters), Seconds: walkSeconds(egressMeters, speed),
		})
	}

	if len(legs) == 0 {
		return n.walkOnly(from, to, 0, speed, at)
	}

	var walkMeters int
	var rides int
	for _, leg := range legs {
		if leg.Kind == "walk" {
			walkMeters += leg.Meters
		} else {
			rides++
		}
	}
	return journeyItinerary{
		Depart: at, Arrive: arrive, Seconds: arrive - at,
		Transfers: max(0, rides-1), WalkMeters: walkMeters, Tags: []string{"fastest"}, Legs: legs,
	}
}

func (n *routeNetwork) walkOnly(from, to latLon, meters, speed float64, at int64) journeyItinerary {
	secs := walkSeconds(meters, speed)
	return journeyItinerary{
		Depart: at, Arrive: at + secs, Seconds: secs, WalkMeters: int(meters), Tags: []string{"fastest"},
		Legs: []journeyLeg{{
			Kind: "walk", Mode: "walk", From: from, To: to,
			Meters: int(meters), Seconds: secs,
		}},
	}
}

type boarding struct {
	run, day, board int
	depart          int64
	parent          *routeLabel
}

type routeLabel struct {
	at     int64
	parent *routeLabel
	stop   int
	kind   uint8
	meters float64
	// labelRide
	pattern, day, run, board, alight int
}

const (
	labelAccess uint8 = iota
	labelWalk
	labelRide
)

type nearbyStop struct {
	idx    int
	meters float64
}

func (n *routeNetwork) nearby(p latLon, radius float64, limit int) []nearbyStop {
	out := make([]nearbyStop, 0, 32)
	for i := range n.stops {
		d := haversine(p.Lat, p.Lon, n.stops[i].lat, n.stops[i].lon)
		if d <= radius {
			out = append(out, nearbyStop{idx: i, meters: d * walkDetour})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].meters < out[j].meters })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// earliest is the first run on the pattern that departs position pos at or after t, over the
// three service days. Run lists are sorted by departure at every position (no overtaking).
func (p *routePattern) earliest(pos int, t int64) (run, day int, ok bool) {
	var bestAt int64
	for d := 0; d < 3; d++ {
		list := p.days[d]
		base := p.bases[d]
		i := sort.Search(len(list), func(i int) bool {
			return base+int64(p.runs[list[i]].dep[pos]) >= t
		})
		if i >= len(list) {
			continue
		}
		r := list[i]
		at := base + int64(p.runs[r].dep[pos])
		if !ok || at < bestAt {
			run, day, bestAt, ok = int(r), d, at, true
		}
	}
	return run, day, ok
}

func prefixedID(prefix, id string) string {
	if prefix == "" || id == "" {
		return id
	}
	return prefix + ":" + id
}

func walkSeconds(meters, speed float64) int64 {
	if meters < 1 {
		return 0
	}
	return int64(math.Ceil(meters / speed))
}

func haversine(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadius * math.Asin(math.Sqrt(a))
}

func reverseLegs(legs []journeyLeg) []journeyLeg {
	for i, j := 0, len(legs)-1; i < j; i, j = i+1, j-1 {
		legs[i], legs[j] = legs[j], legs[i]
	}
	return legs
}

func (a *App) handleRoutes(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	coord := func(name string) (latLon, bool) {
		a, b, ok := strings.Cut(qs.Get(name), ",")
		lat, e1 := strconv.ParseFloat(a, 64)
		lon, e2 := strconv.ParseFloat(b, 64)
		return latLon{Lat: lat, Lon: lon}, ok && e1 == nil && e2 == nil &&
			lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
	}
	from, ok1 := coord("from")
	to, ok2 := coord("to")
	if !ok1 || !ok2 {
		http.Error(w, `{"error":"from and to are lat,lon"}`, http.StatusBadRequest)
		return
	}
	q := journeyQuery{From: from, To: to}
	q.At, _ = strconv.ParseInt(qs.Get("at"), 10, 64)
	if q.At <= 0 {
		q.At = time.Now().Unix()
	}
	q.WalkSpeed, _ = strconv.ParseFloat(qs.Get("walkSpeed"), 64)

	res := a.routeNetwork(q.At).plan(q)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=15")
	json.NewEncoder(w).Encode(res)
}
