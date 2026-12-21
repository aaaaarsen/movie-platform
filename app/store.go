package main

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

var ErrNotFound = errors.New("not found")

type Movie struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Director  string    `json:"director"`
	Year      int       `json:"year"`
	Rating    *float64  `json:"rating,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Store is the persistence boundary. Handlers depend only on this interface,
// which keeps them unit-testable without a database.
type Store interface {
	Ping(ctx context.Context) error
	List(ctx context.Context, limit, offset int) ([]Movie, error)
	Get(ctx context.Context, id int64) (Movie, error)
	Create(ctx context.Context, m Movie) (Movie, error)
	Delete(ctx context.Context, id int64) error
	Count(ctx context.Context) (int64, error)
}

type PGStore struct{ db *sql.DB }

// OpenPG connects to PostgreSQL, retrying until wait expires (the database
// container may still be starting), then applies pending migrations.
func OpenPG(ctx context.Context, url string, wait time.Duration) (*PGStore, error) {
	db, err := sql.Open("postgres", url)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	deadline := time.Now().Add(wait)
	for {
		pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err = db.PingContext(pctx)
		cancel()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("database not reachable: %w", err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	s := &PGStore{db: db}
	if err := s.migrate(ctx); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *PGStore) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	// Advisory lock: only one replica migrates at a time.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(727274)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		var done bool
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, name).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		body, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *PGStore) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }
func (s *PGStore) Close() error                   { return s.db.Close() }

func (s *PGStore) List(ctx context.Context, limit, offset int) ([]Movie, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, title, director, year, rating, created_at FROM movies ORDER BY id LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Movie{}
	for rows.Next() {
		m, err := scanMovie(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type rowScanner interface{ Scan(dest ...any) error }

func scanMovie(r rowScanner) (Movie, error) {
	var m Movie
	var rating sql.NullFloat64
	if err := r.Scan(&m.ID, &m.Title, &m.Director, &m.Year, &rating, &m.CreatedAt); err != nil {
		return m, err
	}
	if rating.Valid {
		v := rating.Float64
		m.Rating = &v
	}
	return m, nil
}

func (s *PGStore) Get(ctx context.Context, id int64) (Movie, error) {
	m, err := scanMovie(s.db.QueryRowContext(ctx,
		`SELECT id, title, director, year, rating, created_at FROM movies WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Movie{}, ErrNotFound
	}
	return m, err
}

func (s *PGStore) Create(ctx context.Context, m Movie) (Movie, error) {
	return scanMovie(s.db.QueryRowContext(ctx,
		`INSERT INTO movies (title, director, year, rating) VALUES ($1, $2, $3, $4)
		 RETURNING id, title, director, year, rating, created_at`,
		m.Title, m.Director, m.Year, m.Rating))
}

func (s *PGStore) Delete(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM movies WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PGStore) Count(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM movies`).Scan(&n)
	return n, err
}
