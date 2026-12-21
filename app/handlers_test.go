package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeStore struct {
	mu     sync.Mutex
	movies map[int64]Movie
	next   int64
	down   bool
}

func newFake() *fakeStore { return &fakeStore{movies: map[int64]Movie{}, next: 1} }

func (f *fakeStore) Ping(context.Context) error {
	if f.down {
		return errors.New("down")
	}
	return nil
}
func (f *fakeStore) List(_ context.Context, limit, offset int) ([]Movie, error) {
	out := []Movie{}
	for i := int64(1); i < f.next; i++ {
		if m, ok := f.movies[i]; ok {
			out = append(out, m)
		}
	}
	return out, nil
}
func (f *fakeStore) Get(_ context.Context, id int64) (Movie, error) {
	if m, ok := f.movies[id]; ok {
		return m, nil
	}
	return Movie{}, ErrNotFound
}
func (f *fakeStore) Create(_ context.Context, m Movie) (Movie, error) {
	m.ID = f.next
	f.next++
	f.movies[m.ID] = m
	return m, nil
}
func (f *fakeStore) Delete(_ context.Context, id int64) error {
	if _, ok := f.movies[id]; !ok {
		return ErrNotFound
	}
	delete(f.movies, id)
	return nil
}
func (f *fakeStore) Count(context.Context) (int64, error) { return int64(len(f.movies)), nil }

func newTestServer(f *fakeStore) http.Handler {
	return NewServer(f, "test", slog.New(slog.NewTextHandler(io.Discard, nil))).Routes()
}

func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRootAndHealth(t *testing.T) {
	h := newTestServer(newFake())
	if rec := do(h, "GET", "/", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"service":"movie-api"`) {
		t.Fatalf("root: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "GET", "/health", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "healthy") {
		t.Fatalf("health: %d %s", rec.Code, rec.Body)
	}
}

func TestReadyReflectsDatabase(t *testing.T) {
	f := newFake()
	h := newTestServer(f)
	if rec := do(h, "GET", "/ready", ""); rec.Code != 200 {
		t.Fatalf("ready with db up: %d", rec.Code)
	}
	f.down = true
	if rec := do(h, "GET", "/ready", ""); rec.Code != 503 {
		t.Fatalf("ready with db down: %d", rec.Code)
	}
	// liveness must not depend on the database
	if rec := do(h, "GET", "/health", ""); rec.Code != 200 {
		t.Fatalf("health with db down: %d", rec.Code)
	}
}

func TestMovieCRUD(t *testing.T) {
	h := newTestServer(newFake())

	rec := do(h, "POST", "/api/movies", `{"title":"Alien","director":"Ridley Scott","year":1979,"rating":8.5}`)
	if rec.Code != 201 || rec.Header().Get("Location") != "/api/movies/1" {
		t.Fatalf("create: %d %v", rec.Code, rec.Header())
	}
	var m Movie
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || m.ID != 1 || m.Title != "Alien" {
		t.Fatalf("create body: %v %s", err, rec.Body)
	}
	if rec := do(h, "GET", "/api/movies/1", ""); rec.Code != 200 {
		t.Fatalf("get: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/movies", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Alien") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "DELETE", "/api/movies/1", ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/movies/1", ""); rec.Code != 404 {
		t.Fatalf("get after delete: %d", rec.Code)
	}
}

func TestValidation(t *testing.T) {
	h := newTestServer(newFake())
	cases := []struct {
		name, body string
		want       int
	}{
		{"empty title", `{"title":"","year":2000}`, 422},
		{"bad year", `{"title":"X","year":1500}`, 422},
		{"bad rating", `{"title":"X","year":2000,"rating":11}`, 422},
		{"unknown field", `{"title":"X","year":2000,"evil":1}`, 400},
		{"not json", `nope`, 400},
	}
	for _, c := range cases {
		if rec := do(h, "POST", "/api/movies", c.body); rec.Code != c.want {
			t.Errorf("%s: got %d want %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
	}
	if rec := do(h, "GET", "/api/movies/abc", ""); rec.Code != 400 {
		t.Errorf("non-numeric id: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/movies/99", ""); rec.Code != 404 {
		t.Errorf("delete missing: %d", rec.Code)
	}
}

func TestMetricsExposition(t *testing.T) {
	h := newTestServer(newFake())
	do(h, "GET", "/", "")
	do(h, "GET", "/api/movies/zzz", "")
	rec := do(h, "GET", "/metrics", "")
	body := rec.Body.String()
	for _, want := range []string{
		`movie_app_info{version="test"} 1`,
		`movie_app_db_up 1`,
		`http_requests_total{handler="root",method="GET",code="200"} 1`,
		`http_requests_total{handler="movies_get",method="GET",code="400"} 1`,
		`http_request_duration_seconds_count{handler="root"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q\n%s", want, body)
		}
	}
}
