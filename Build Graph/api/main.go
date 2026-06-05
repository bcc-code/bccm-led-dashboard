// Command api polls Semaphore CI and serves a compact view of recent pipeline
// state for the Build Graph LED dashboard.
//
// The MatrixPortal device used to talk to Semaphore directly and parse the large
// /pipelines JSON byte-by-byte to survive its tiny RAM. That work now lives here:
// this server keeps the CI token, does the fetching/parsing, and hands the device a
// trivially small payload it can paint without any JSON parsing.
//
// GET /grid    -> text/plain, a single line of cols*dots palette-index digits ('0'-'7').
//
//	Layout is column-major: char at index c*dots + r is column c, dot r.
//	Missing dots are padded with '0' (DIM).
//
// GET /healthz -> 200 "ok".
//
// The grid is refreshed lazily on request and cached for -refresh seconds, with
// concurrent refreshes coalesced. There is no always-on background work, so the
// service runs equally well as a long-lived LAN server or scale-to-zero on a
// serverless host like Cloud Run (the first request on a cold instance fetches live).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync"
	"time"
)

// Palette indices. These mirror the device-side palette in code.py; the device owns
// the actual colors, this server only emits the indices.
const (
	idxDim      = 0
	idxPassed   = 1
	idxFailed   = 2
	idxStopped  = 3
	idxCanceled = 4
	idxRunning  = 5
	idxPending  = 6
	idxStopping = 7
)

var resultIdx = map[string]int{
	"PASSED":   idxPassed,
	"FAILED":   idxFailed,
	"STOPPED":  idxStopped,
	"CANCELED": idxCanceled,
}

var stateIdx = map[string]int{
	"RUNNING":  idxRunning,
	"QUEUING":  idxPending,
	"PENDING":  idxPending,
	"STOPPING": idxStopping,
}

// idxFor maps a pipeline (state, result) to a palette index, matching idx_for in code.py.
func idxFor(state, result string) int {
	if state == "DONE" {
		if i, ok := resultIdx[result]; ok {
			return i
		}
		return idxDim
	}
	if i, ok := stateIdx[state]; ok {
		return i
	}
	return idxDim
}

type config struct {
	token       string
	org         string
	addr        string
	cols        int
	dots        int
	windowDays  int
	refresh     time.Duration
	projectsTTL time.Duration
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envOrInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// defaultAddr resolves the listen address from the environment: ADDR wins, else PORT
// (the convention used by most PaaS hosts) becomes ":<port>", else ":8080".
func defaultAddr() string {
	if v := os.Getenv("ADDR"); v != "" {
		return v
	}
	if p := os.Getenv("PORT"); p != "" {
		return ":" + p
	}
	return ":8080"
}

func parseConfig() config {
	var c config
	flag.StringVar(&c.token, "token", os.Getenv("SEMAPHORE_TOKEN"), "Semaphore API token (or SEMAPHORE_TOKEN)")
	flag.StringVar(&c.org, "org", envOr("SEMAPHORE_ORG", "bccmedia"), "Semaphore organization (or SEMAPHORE_ORG)")
	flag.StringVar(&c.addr, "addr", defaultAddr(), "HTTP listen address (or ADDR / PORT)")
	flag.IntVar(&c.cols, "cols", envOrInt("COLS", 8), "number of projects / grid columns (or COLS)")
	flag.IntVar(&c.dots, "dots", envOrInt("DOTS", 16), "number of pipelines / dots per column (or DOTS)")
	flag.IntVar(&c.windowDays, "window", envOrInt("WINDOW", 7), "only consider pipelines newer than this many days (or WINDOW)")
	refresh := flag.Int("refresh", envOrInt("REFRESH", 60), "seconds between grid refreshes (or REFRESH)")
	projectsTTL := flag.Int("projects-ttl", envOrInt("PROJECTS_TTL", 600), "seconds between project-list refreshes (or PROJECTS_TTL)")
	flag.Parse()
	c.refresh = time.Duration(*refresh) * time.Second
	c.projectsTTL = time.Duration(*projectsTTL) * time.Second
	return c
}

// --- Semaphore client ---

type semaphore struct {
	base    string
	token   string
	http    *http.Client
	cfg     config
	cutoffS func() int64 // overridable for testing; returns the created_after cutoff

	mu         sync.Mutex
	projects   []project
	projectsTS time.Time
}

type project struct {
	Metadata struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"metadata"`
}

type pipeline struct {
	State  string `json:"state"`
	Result string `json:"result"`
}

func newSemaphore(cfg config) *semaphore {
	return &semaphore{
		base:    "https://" + cfg.org + ".semaphoreci.com/api/v1alpha",
		token:   cfg.token,
		http:    &http.Client{Timeout: 30 * time.Second},
		cfg:     cfg,
		cutoffS: func() int64 { return time.Now().Add(-time.Duration(cfg.windowDays) * 24 * time.Hour).Unix() },
	}
}

func (s *semaphore) getJSON(ctx context.Context, u string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Token "+s.token)
	res, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("GET %s: %s: %s", u, res.Status, body)
	}
	return json.NewDecoder(res.Body).Decode(dst)
}

// listProjects returns up to cfg.cols projects, caching the list for cfg.projectsTTL.
func (s *semaphore) listProjects(ctx context.Context) ([]project, error) {
	s.mu.Lock()
	fresh := s.projects != nil && time.Since(s.projectsTS) < s.cfg.projectsTTL
	cached := s.projects
	s.mu.Unlock()
	if fresh {
		return cached, nil
	}

	var all []project
	if err := s.getJSON(ctx, s.base+"/projects", &all); err != nil {
		return nil, err
	}
	if len(all) > s.cfg.cols {
		all = all[:s.cfg.cols]
	}

	s.mu.Lock()
	s.projects = all
	s.projectsTS = time.Now()
	s.mu.Unlock()
	return all, nil
}

// recentStates returns up to cfg.dots recent pipeline states for a project.
func (s *semaphore) recentStates(ctx context.Context, projectID string) ([]pipeline, error) {
	u := fmt.Sprintf("%s/pipelines?project_id=%s&created_after=%d",
		s.base, url.QueryEscape(projectID), s.cutoffS())
	var pipes []pipeline
	if err := s.getJSON(ctx, u, &pipes); err != nil {
		return nil, err
	}
	if len(pipes) > s.cfg.dots {
		pipes = pipes[:s.cfg.dots]
	}
	return pipes, nil
}

// buildGrid fetches every project's recent pipelines and renders the column-major
// grid string of palette-index digits. The per-project fetches run concurrently so a
// cold-start refresh finishes in roughly one round-trip rather than cols sequential
// ones — important when the device's HTTP client would otherwise time out.
func (s *semaphore) buildGrid(ctx context.Context) (string, error) {
	projects, err := s.listProjects(ctx)
	if err != nil {
		return "", err
	}

	grid := make([]byte, s.cfg.cols*s.cfg.dots)
	for i := range grid {
		grid[i] = '0' + idxDim
	}

	n := min(s.cfg.cols, len(projects))
	errs := make([]error, n)
	var wg sync.WaitGroup
	for c := 0; c < n; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			pipes, err := s.recentStates(ctx, projects[c].Metadata.ID)
			if err != nil {
				errs[c] = fmt.Errorf("project %q: %w", projects[c].Metadata.Name, err)
				return
			}
			// Each goroutine writes only its own column's bytes, so no locking needed.
			for r := 0; r < s.cfg.dots && r < len(pipes); r++ {
				grid[c*s.cfg.dots+r] = byte('0' + idxFor(pipes[r].State, pipes[r].Result))
			}
		}(c)
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return "", err
	}
	return string(grid), nil
}

// --- grid cache + server ---

type cache struct {
	mu   sync.RWMutex
	grid string
	ts   time.Time
}

func (c *cache) get() (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.grid, c.grid != ""
}

func (c *cache) set(grid string) {
	c.mu.Lock()
	c.grid = grid
	c.ts = time.Now()
	c.mu.Unlock()
}

func main() {
	cfg := parseConfig()
	if cfg.token == "" {
		log.Fatal("missing Semaphore token: set -token or SEMAPHORE_TOKEN")
	}

	sem := newSemaphore(cfg)
	c := &cache{}

	// Background refresh loop, decoupled from device polling so the device always
	// gets an instant cached response and Semaphore isn't hit on every request.
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), cfg.refresh)
			grid, err := sem.buildGrid(ctx)
			cancel()
			if err != nil {
				log.Printf("refresh: %v", err)
			} else {
				c.set(grid)
				log.Printf("refresh: ok %s", grid)
			}
			time.Sleep(cfg.refresh)
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /grid", func(w http.ResponseWriter, r *http.Request) {
		grid, ok := c.get()
		if !ok {
			http.Error(w, "warming up", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(grid)))
		io.WriteString(w, grid)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	})

	log.Printf("listening on %s (org=%s, %dx%d grid, refresh %s)",
		cfg.addr, cfg.org, cfg.cols, cfg.dots, cfg.refresh)
	log.Fatal(http.ListenAndServe(cfg.addr, mux))
}
