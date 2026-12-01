package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/connected-tech/qa-test-runs/internal/store"
)

const (
	maxBodyBytes = 64 << 10
	maxIDLen     = 100
	maxClipLen   = 255
	maxAuthorLen = 100
	maxNoteLen   = 5000
)

type Server struct {
	Store    *store.Store
	ClipsDir string 
	WebDir   string
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/test-runs", s.createRun)
	mux.HandleFunc("GET /api/test-runs", s.searchRuns)
	mux.HandleFunc("GET /api/test-runs/{id}", s.getRun)
	mux.HandleFunc("GET /api/test-runs/{id}/notes", s.listNotes)
	mux.HandleFunc("POST /api/test-runs/{id}/notes", s.addNote)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.Handle("GET /clips/", http.StripPrefix("/clips/", http.FileServer(http.Dir(s.ClipsDir))))
	if s.WebDir != "" {
		mux.Handle("GET /", spaHandler(s.WebDir))
	}
	return logRequests(mux)
}

type runJSON struct {
	ID           int64   `json:"id"`
	StationID    string  `json:"station_id"`
	EventID      string  `json:"event_id"`
	SerialNumber string  `json:"serial_number"`
	TestedAt     string  `json:"tested_at"`     
	TestedAtUTC  string  `json:"tested_at_utc"`
	Result       string  `json:"result"`
	ClipFile     *string `json:"clip_file"`
	ClipURL      *string `json:"clip_url"`
	ClipStatus string `json:"clip_status"`
	ReceivedAt string `json:"received_at"`
	NoteCount  int    `json:"note_count"`
}

type noteJSON struct {
	ID        int64  `json:"id"`
	TestRunID int64  `json:"test_run_id"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

type fieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (s *Server) toJSON(r store.TestRun) runJSON {
	out := runJSON{
		ID: r.ID, StationID: r.StationID, EventID: r.EventID, SerialNumber: r.SerialNumber,
		TestedAt: r.TestedAtRaw, TestedAtUTC: r.TestedAt.UTC().Format(time.RFC3339Nano),
		Result: r.Result, ClipFile: r.ClipFile, ClipStatus: "none",
		ReceivedAt: r.ReceivedAt.UTC().Format(time.RFC3339Nano), NoteCount: r.NoteCount,
	}
	if r.ClipFile != nil {
		url := "/clips/" + *r.ClipFile
		out.ClipURL = &url
		out.ClipStatus = "pending"
		if fi, err := os.Stat(filepath.Join(s.ClipsDir, *r.ClipFile)); err == nil && fi.Mode().IsRegular() {
			out.ClipStatus = "available"
		}
	}
	return out
}

func toNoteJSON(n store.Note) noteJSON {
	return noteJSON{ID: n.ID, TestRunID: n.TestRunID, Author: n.Author, Body: n.Body,
		CreatedAt: n.CreatedAt.UTC().Format(time.RFC3339Nano)}
}

func (s *Server) createRun(w http.ResponseWriter, r *http.Request) {
	run, errs := decodeRun(w, r)
	if len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":   "invalid_request",
			"message": "request rejected, no run was stored",
			"errors":  errs,
		})
		return
	}

	saved, outcome, err := s.Store.Ingest(r.Context(), run)
	if err != nil {
		internalError(w, err)
		return
	}
	switch outcome {
	case store.Created:
		writeJSON(w, http.StatusCreated, map[string]any{"id": saved.ID, "status": "created", "run": s.toJSON(saved)})
	case store.Duplicate:
		writeJSON(w, http.StatusOK, map[string]any{"id": saved.ID, "status": "duplicate", "run": s.toJSON(saved)})
	case store.Conflict:
		writeJSON(w, http.StatusConflict, map[string]any{
			"id":      saved.ID,
			"status":  "conflict",
			"error":   "conflict",
			"message": "station_id + event_id already stored with different data; the original was kept",
			"run":     s.toJSON(saved),
		})
	}
}

func decodeRun(w http.ResponseWriter, r *http.Request) (store.TestRun, []fieldError) {
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err := dec.Decode(&raw); err != nil || raw == nil {
		return store.TestRun{}, []fieldError{{"body", "body must be one JSON object describing one test run"}}
	}
	if dec.More() {
		return store.TestRun{}, []fieldError{{"body", "send exactly one JSON object per request"}}
	}

	var errs []fieldError
	reqString := func(field string, max int) string {
		v, ok := raw[field]
		if !ok || string(v) == "null" {
			errs = append(errs, fieldError{field, "is required"})
			return ""
		}
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			errs = append(errs, fieldError{field, "must be a JSON string (send \"017\", not 17, to keep leading zeros)"})
			return ""
		}
		s = strings.TrimSpace(s)
		switch {
		case s == "":
			errs = append(errs, fieldError{field, "must not be empty"})
		case utf8.RuneCountInString(s) > max:
			errs = append(errs, fieldError{field, "is too long (max " + strconv.Itoa(max) + " characters)"})
		}
		return s
	}

	run := store.TestRun{
		StationID:    reqString("station_id", maxIDLen),
		EventID:      reqString("event_id", maxIDLen),
		SerialNumber: reqString("serial_number", maxIDLen),
	}

	if testedAt := reqString("tested_at", 64); testedAt != "" {
		t, err := time.Parse(time.RFC3339Nano, testedAt)
		if err != nil {
			errs = append(errs, fieldError{"tested_at", "must be RFC 3339 with a time zone, e.g. 2026-11-20T09:12:00+07:00"})
		} else {
			run.TestedAt, run.TestedAtRaw = t, testedAt
		}
	}

	if result := reqString("result", 10); result != "" {
		if result != "PASS" && result != "FAIL" {
			errs = append(errs, fieldError{"result", `must be "PASS" or "FAIL"`})
		}
		run.Result = result
	}

	if v, ok := raw["clip_file"]; ok && string(v) != "null" {
		var clip string
		if err := json.Unmarshal(v, &clip); err != nil {
			errs = append(errs, fieldError{"clip_file", "must be a file name string or null"})
		} else {
			clip = strings.TrimSpace(clip)
			switch {
			case clip == "":
				errs = append(errs, fieldError{"clip_file", "must be a file name or null (use null when there is no clip)"})
			case len(clip) > maxClipLen:
				errs = append(errs, fieldError{"clip_file", "is too long"})
			case strings.ContainsAny(clip, `/\`) || clip == "." || clip == "..":
				errs = append(errs, fieldError{"clip_file", "must be a plain file name without a path"})
			default:
				run.ClipFile = &clip
			}
		}
	}
	return run, errs
}

func (s *Server) searchRuns(w http.ResponseWriter, r *http.Request) {
	serial := r.URL.Query().Get("serial_number")
	if strings.TrimSpace(serial) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request",
			"errors": []fieldError{{"serial_number", "query parameter is required"}}})
		return
	}
	runs, err := s.Store.RunsBySerial(r.Context(), serial)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]runJSON, 0, len(runs))
	for _, run := range runs {
		out = append(out, s.toJSON(run))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"serial_number": serial,
		"found":         len(out) > 0,
		"order":         "tested_at desc",
		"runs":          out,
	})
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	run, err := s.Store.GetRun(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		notFound(w, "test run not found")
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toJSON(run))
}

func (s *Server) listNotes(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	notes, err := s.Store.Notes(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		notFound(w, "test run not found")
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	out := make([]noteJSON, 0, len(notes))
	for _, n := range notes {
		out = append(out, toNoteJSON(n))
	}
	writeJSON(w, http.StatusOK, map[string]any{"test_run_id": id, "notes": out})
}

func (s *Server) addNote(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Author string `json:"author"`
		Body   string `json:"body"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request",
			"errors": []fieldError{{"body", "must be JSON {\"author\": \"...\", \"body\": \"...\"}"}}})
		return
	}
	in.Author, in.Body = strings.TrimSpace(in.Author), strings.TrimSpace(in.Body)
	var errs []fieldError
	if in.Author == "" {
		errs = append(errs, fieldError{"author", "must not be empty"})
	} else if utf8.RuneCountInString(in.Author) > maxAuthorLen {
		errs = append(errs, fieldError{"author", "is too long"})
	}
	if in.Body == "" {
		errs = append(errs, fieldError{"body", "must not be empty"})
	} else if utf8.RuneCountInString(in.Body) > maxNoteLen {
		errs = append(errs, fieldError{"body", "is too long"})
	}
	if len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_request", "errors": errs})
		return
	}
	note, err := s.Store.AddNote(r.Context(), id, in.Author, in.Body)
	if errors.Is(err, store.ErrNotFound) {
		notFound(w, "test run not found")
		return
	} else if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toNoteJSON(note))
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		notFound(w, "test run not found")
		return 0, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func notFound(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "not_found", "message": msg})
}

func internalError(w http.ResponseWriter, err error) {
	log.Printf("internal error: %v", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal", "message": "internal server error"})
}

func spaHandler(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dir, filepath.FromSlash(filepath.Clean("/"+r.URL.Path)))
		if fi, err := os.Stat(p); err != nil || fi.IsDir() {
			http.ServeFile(w, r, filepath.Join(dir, "index.html"))
			return
		}
		fs.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) { s.status = code; s.ResponseWriter.WriteHeader(code) }

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), rec.status, time.Since(start).Round(time.Millisecond))
		}
	})
}
