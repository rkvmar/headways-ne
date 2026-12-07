package server

import (
	"context"
	"log"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// staticLoadConcurrency keeps the big feeds from starving each other's 60s
// HTTP timeout while a fresh deploy downloads everything at once.
const staticLoadConcurrency = 3

type Agency interface {
	ID() string
	Name() string
	ShortName() string
	PollInterval() time.Duration
	LoadStatic(ctx context.Context) (*GTFS, error)
	Poll(ctx context.Context, g *GTFS, f *Feed) error
}

var (
	registryMu sync.Mutex
	registry   []Agency
)

func Register(a Agency) {
	registryMu.Lock()
	registry = append(registry, a)
	registryMu.Unlock()
}

type Runtime struct {
	Agency Agency
	GTFS   *GTFS
	Feed   *Feed
}

type App struct {
	dir      string
	runtimes []*Runtime
	mu       sync.RWMutex
	loadSem  chan struct{}

	routeMu  sync.Mutex
	routeNet *routeNetwork
	routeKey string
}

var currentApp *App

func New(dir string) *App {
	a := &App{dir: dir, loadSem: make(chan struct{}, staticLoadConcurrency)}
	currentApp = a
	return a
}

func (a *App) Start(ctx context.Context) {
	registryMu.Lock()
	agencies := append([]Agency(nil), registry...)
	registryMu.Unlock()

	for i, agency := range agencies {
		go a.runAgency(ctx, agency, time.Duration(i)*1500*time.Millisecond)
	}
}

func (a *App) runAgency(ctx context.Context, agency Agency, stagger time.Duration) {
	log.Printf("%s: loading static GTFS", agency.ID())
	g, err := a.loadStatic(ctx, agency)
	if err != nil {
		log.Printf("%s: static GTFS: %v", agency.ID(), err)
		return
	}
	g.Prefix = agency.ID()
	feed := NewFeed()

	a.mu.Lock()
	a.runtimes = append(a.runtimes, &Runtime{Agency: agency, GTFS: g, Feed: feed})
	a.mu.Unlock()
	log.Printf("%s: static GTFS ready", agency.ID())

	poll := func() {
		start := time.Now()
		if err := agency.Poll(ctx, g, feed); err != nil {
			log.Printf("%s: poll: %v", agency.ID(), err)
			return
		}
		log.Printf("%s: polled in %s", agency.ID(), time.Since(start).Round(time.Millisecond))
	}

	// Spread the first poll, then jitter each cycle so agencies that share an
	// interval never stay in lockstep.
	if !sleep(ctx, stagger) {
		return
	}
	poll()
	for {
		if !sleep(ctx, jitter(agency.PollInterval())) {
			return
		}
		poll()
	}
}

// loadStatic retries with backoff; a failed download on a fresh deploy used to
// leave that agency missing until the next restart.
func (a *App) loadStatic(ctx context.Context, agency Agency) (*GTFS, error) {
	wait := 30 * time.Second
	for {
		select {
		case a.loadSem <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		g, err := agency.LoadStatic(ctx)
		<-a.loadSem
		if err == nil {
			return g, nil
		}
		if ctx.Err() != nil {
			return nil, err
		}
		log.Printf("%s: static GTFS: %v (retrying in %s)", agency.ID(), err, wait)
		if !sleep(ctx, wait) {
			return nil, err
		}
		if wait < 10*time.Minute {
			wait *= 2
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func jitter(d time.Duration) time.Duration {
	if d <= 0 {
		return d
	}
	return d - d/10 + time.Duration(rand.Int63n(int64(d/5)+1))
}

func (a *App) runtimesSnapshot() []*Runtime {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]*Runtime(nil), a.runtimes...)
}

func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api", a.handleGraphQL)
	mux.HandleFunc("GET /routes", a.handleRoutes)
	mux.HandleFunc("/server.json", func(w http.ResponseWriter, r *http.Request) {
		a.serveFile(w, "server.json")
	})
	mux.HandleFunc("/agencies.json", func(w http.ResponseWriter, r *http.Request) {
		a.serveFile(w, "agencies.json")
	})
	return cors(mux)
}

func (a *App) serveFile(w http.ResponseWriter, name string) {
	data, err := os.ReadFile(filepath.Join(a.dir, name))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(data)
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
