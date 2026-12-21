package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type Server struct {
	store   Store
	metrics *Metrics
	version string
	host    string
	log     *slog.Logger
}

func NewServer(store Store, version string, log *slog.Logger) *Server {
	h, _ := os.Hostname()
	return &Server{store: store, metrics: NewMetrics(), version: version, host: h, log: log}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	m := s.metrics.Instrument
	mux.HandleFunc("GET /{$}", m("root", s.root))
	mux.HandleFunc("GET /health", m("health", s.health))
	mux.HandleFunc("GET /ready", m("ready", s.ready))
	mux.HandleFunc("GET /metrics", s.metricsHandler)
	mux.HandleFunc("GET /api/movies", m("movies_list", s.list))
	mux.HandleFunc("POST /api/movies", m("movies_create", s.create))
	mux.HandleFunc("GET /api/movies/{id}", m("movies_get", s.get))
	mux.HandleFunc("DELETE /api/movies/{id}", m("movies_delete", s.remove))
	return s.recoverer(s.logging(mux))
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) root(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok", "service": "movie-api", "version": s.version, "hostname": s.host,
	})
}

// health = liveness: the process is up. It never touches the database.
func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "healthy"})
}

// ready = readiness: the app can actually serve traffic (database reachable).
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready", "database": "down"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready", "database": "up"})
}

func (s *Server) metricsHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	dbUp := s.store.Ping(ctx) == nil
	var n int64
	if dbUp {
		n, _ = s.store.Count(ctx)
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(s.metrics.Render(s.version, n, dbUp)))
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	limit := clamp(atoiDefault(r.URL.Query().Get("limit"), 50), 1, 200)
	offset := max(atoiDefault(r.URL.Query().Get("offset"), 0), 0)
	items, err := s.store.List(r.Context(), limit, offset)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "limit": limit, "offset": offset})
}

type createReq struct {
	Title    string   `json:"title"`
	Director string   `json:"director"`
	Year     int      `json:"year"`
	Rating   *float64 `json:"rating"`
}

func (c createReq) validate() string {
	c.Title = strings.TrimSpace(c.Title)
	switch {
	case c.Title == "" || len(c.Title) > 200:
		return "title must be 1-200 characters"
	case c.Year < 1888 || c.Year > 2100:
		return "year must be between 1888 and 2100"
	case c.Rating != nil && (*c.Rating < 0 || *c.Rating > 10):
		return "rating must be between 0 and 10"
	}
	return ""
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req createReq
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if msg := req.validate(); msg != "" {
		writeErr(w, http.StatusUnprocessableEntity, msg)
		return
	}
	m, err := s.store.Create(r.Context(), Movie{
		Title: strings.TrimSpace(req.Title), Director: strings.TrimSpace(req.Director),
		Year: req.Year, Rating: req.Rating,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Location", "/api/movies/"+strconv.FormatInt(m.ID, 10))
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	m, err := s.store.Get(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := s.store.Delete(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "movie not found")
		return
	}
	s.log.Error("request failed", "err", err)
	writeErr(w, http.StatusInternalServerError, "internal error")
}

func parseID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeErr(w, http.StatusBadRequest, "id must be a positive integer")
		return 0, false
	}
	return id, true
}

func atoiDefault(s string, def int) int {
	if v, err := strconv.Atoi(s); err == nil {
		return v
	}
	return def
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/metrics" || r.URL.Path == "/health" {
			return // do not flood logs with probes
		}
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", sw.code,
			"duration_ms", time.Since(start).Milliseconds(), "remote", r.Header.Get("X-Forwarded-For"))
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "value", rec)
				writeErr(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
