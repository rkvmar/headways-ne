package server

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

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

	routeMu  sync.Mutex
	routeNet *routeNetwork
	routeKey string
}

var currentApp *App

func New(dir string) *App {
	a := &App{dir: dir}
	currentApp = a
	return a
}

func (a *App) Start(ctx context.Context) {
	registryMu.Lock()
	agencies := append([]Agency(nil), registry...)
	registryMu.Unlock()

	for _, agency := range agencies {
		go a.runAgency(ctx, agency)
	}
}

func (a *App) runAgency(ctx context.Context, agency Agency) {
	log.Printf("%s: loading static GTFS", agency.ID())
	g, err := agency.LoadStatic(ctx)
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
	poll()

	ticker := time.NewTicker(agency.PollInterval())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			poll()
		}
	}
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
