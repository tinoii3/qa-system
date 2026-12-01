package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"time"

	_ "github.com/lib/pq"
)

//go:embed schema.sql
var schemaSQL string

type TestRun struct {
	ID           int64
	StationID    string
	EventID      string
	SerialNumber string
	TestedAt     time.Time
	TestedAtRaw  string
	Result       string
	ClipFile     *string
	ReceivedAt   time.Time
	NoteCount    int
}

type Note struct {
	ID        int64
	TestRunID int64
	Author    string
	Body      string
	CreatedAt time.Time
}

type IngestOutcome int

const (
	Created IngestOutcome = iota
	Duplicate
	Conflict
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, dsn string) (*Store, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(20)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, fmt.Errorf("cannot reach database: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) DB() *sql.DB  { return s.db }
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, schemaSQL)
	return err
}

func (s *Store) Ingest(ctx context.Context, in TestRun) (TestRun, IngestOutcome, error) {
	in.TestedAt = normalizeTime(in.TestedAt)

	var id int64
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO test_runs (station_id, event_id, serial_number, tested_at, tested_at_raw, result, clip_file)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (station_id, event_id) DO NOTHING
		RETURNING id`,
		in.StationID, in.EventID, in.SerialNumber, in.TestedAt, in.TestedAtRaw, in.Result, in.ClipFile,
	).Scan(&id)

	switch {
	case err == nil:
		run, err := s.GetRun(ctx, id)
		return run, Created, err
	case errors.Is(err, sql.ErrNoRows):
		existing, err := s.getRunByKey(ctx, in.StationID, in.EventID)
		if err != nil {
			return TestRun{}, 0, err
		}
		if sameRun(existing, in) {
			return existing, Duplicate, nil
		}
		return existing, Conflict, nil
	default:
		return TestRun{}, 0, err
	}
}

func sameRun(a, b TestRun) bool {
	return a.StationID == b.StationID &&
		a.EventID == b.EventID &&
		a.SerialNumber == b.SerialNumber &&
		a.TestedAt.Equal(b.TestedAt) &&
		a.Result == b.Result &&
		equalPtr(a.ClipFile, b.ClipFile)
}

func equalPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// PostgreSQL keeps microseconds; truncate so a re-sent value compares equal.
func normalizeTime(t time.Time) time.Time { return t.Truncate(time.Microsecond) }

const runColumns = `
	r.id, r.station_id, r.event_id, r.serial_number, r.tested_at, r.tested_at_raw,
	r.result, r.clip_file, r.received_at,
	(SELECT count(*) FROM qa_notes n WHERE n.test_run_id = r.id)`

func scanRun(sc interface{ Scan(...any) error }) (TestRun, error) {
	var r TestRun
	var clip sql.NullString
	err := sc.Scan(&r.ID, &r.StationID, &r.EventID, &r.SerialNumber, &r.TestedAt, &r.TestedAtRaw,
		&r.Result, &clip, &r.ReceivedAt, &r.NoteCount)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if clip.Valid {
		c := clip.String
		r.ClipFile = &c
	}
	return r, err
}

func (s *Store) GetRun(ctx context.Context, id int64) (TestRun, error) {
	return scanRun(s.db.QueryRowContext(ctx, `SELECT `+runColumns+` FROM test_runs r WHERE r.id = $1`, id))
}

func (s *Store) getRunByKey(ctx context.Context, stationID, eventID string) (TestRun, error) {
	return scanRun(s.db.QueryRowContext(ctx,
		`SELECT `+runColumns+` FROM test_runs r WHERE r.station_id = $1 AND r.event_id = $2`, stationID, eventID))
}

func (s *Store) RunsBySerial(ctx context.Context, serial string) ([]TestRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+runColumns+`
		FROM test_runs r
		WHERE r.serial_number = $1
		ORDER BY r.tested_at DESC, r.id DESC`, serial)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := []TestRun{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

func (s *Store) AddNote(ctx context.Context, runID int64, author, body string) (Note, error) {
	n := Note{TestRunID: runID, Author: author, Body: body}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO qa_notes (test_run_id, author, body)
		SELECT id, $2, $3 FROM test_runs WHERE id = $1
		RETURNING id, created_at`, runID, author, body).Scan(&n.ID, &n.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Note{}, ErrNotFound
	}
	return n, err
}

func (s *Store) Notes(ctx context.Context, runID int64) ([]Note, error) {
	if _, err := s.GetRun(ctx, runID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, test_run_id, author, body, created_at
		FROM qa_notes WHERE test_run_id = $1 ORDER BY created_at, id`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notes := []Note{}
	for rows.Next() {
		var n Note
		if err := rows.Scan(&n.ID, &n.TestRunID, &n.Author, &n.Body, &n.CreatedAt); err != nil {
			return nil, err
		}
		notes = append(notes, n)
	}
	return notes, rows.Err()
}

func (s *Store) Reset(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `TRUNCATE qa_notes, test_runs RESTART IDENTITY`)
	return err
}
