package api_test

// These tests run the real HTTP handlers against a real PostgreSQL database.
// Each test gets its own fresh schema, so the suite can be re-run any number
// of times and never touches the data the QA page uses.
//
//	TEST_DATABASE_URL (default: DATABASE_URL, then postgres://qa:qa@localhost:5432/qa?sslmode=disable)

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/connected-tech/qa-test-runs/internal/api"
	"github.com/connected-tech/qa-test-runs/internal/config"
	"github.com/connected-tech/qa-test-runs/internal/store"
)

var fixturesDir = filepath.Join("..", "..", "..", "fixtures")

// ---------- harness ----------

type env struct {
	t      *testing.T
	dsn    string // points at this test's private schema
	store  *store.Store
	server *httptest.Server
}

func baseDSN() string {
	if v := os.Getenv("TEST_DATABASE_URL"); v != "" {
		return v
	}
	return config.DatabaseURL()
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	admin, err := sql.Open("postgres", baseDSN())
	if err == nil {
		err = admin.PingContext(ctx)
	}
	if err != nil {
		t.Fatalf("tests need PostgreSQL (start it with `docker compose up -d db` or set TEST_DATABASE_URL): %v", err)
	}
	schema := fmt.Sprintf("test_%d_%d", time.Now().UnixNano(), rand.Intn(1e6))
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})

	u, err := url.Parse(baseDSN())
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	e := &env{t: t, dsn: u.String()}
	e.start()
	t.Cleanup(e.stop)
	return e
}

// start opens a new DB pool and a new HTTP server, like booting the app.
func (e *env) start() {
	e.t.Helper()
	st, err := store.Open(context.Background(), e.dsn)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	e.store = st
	e.server = httptest.NewServer((&api.Server{Store: st, ClipsDir: filepath.Join(fixturesDir, "clips")}).Routes())
}

func (e *env) stop() {
	if e.server != nil {
		e.server.Close()
		e.store.Close()
		e.server, e.store = nil, nil
	}
}

// restart simulates shutting the whole app down and starting it again.
func (e *env) restart() { e.stop(); e.start() }

type resp struct {
	Status int
	Body   map[string]any
}

func (e *env) do(method, path string, body []byte) resp {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.server.URL+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := resp{Status: res.StatusCode}
	_ = json.Unmarshal(raw, &out.Body)
	return out
}

func (e *env) postRun(body []byte) resp { return e.do("POST", "/api/test-runs", body) }

func (e *env) search(serial string) []map[string]any {
	e.t.Helper()
	r := e.do("GET", "/api/test-runs?serial_number="+url.QueryEscape(serial), nil)
	if r.Status != 200 {
		e.t.Fatalf("search %s: status %d", serial, r.Status)
	}
	var runs []map[string]any
	for _, x := range r.Body["runs"].([]any) {
		runs = append(runs, x.(map[string]any))
	}
	return runs
}

func (e *env) seed() {
	e.t.Helper()
	var items []json.RawMessage
	if err := json.Unmarshal(fixture(e.t, "seed.json"), &items); err != nil {
		e.t.Fatal(err)
	}
	for _, it := range items {
		if r := e.postRun(it); r.Status != 201 {
			e.t.Fatalf("seed: status %d %v", r.Status, r.Body)
		}
	}
}

// count reads straight from the database, not through the API.
func (e *env) count(where string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.store.DB().QueryRow("SELECT count(*) FROM test_runs WHERE "+where, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) runID(station, event string) int64 {
	e.t.Helper()
	var id int64
	if err := e.store.DB().QueryRow(`SELECT id FROM test_runs WHERE station_id=$1 AND event_id=$2`, station, event).Scan(&id); err != nil {
		e.t.Fatalf("run %s/%s: %v", station, event, err)
	}
	return id
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixturesDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func id(r resp) int64 { v, _ := r.Body["id"].(float64); return int64(v) }

// fire sends the same body n times at the same instant and returns all responses.
func (e *env) fire(n int, bodies func(i int) []byte) []resp {
	e.t.Helper()
	var wg sync.WaitGroup
	start := make(chan struct{})
	out := make([]resp, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start // all goroutines are released together
			out[i] = e.postRun(bodies(i))
		}(i)
	}
	close(start)
	wg.Wait()
	return out
}

func TestConcurrentIdenticalNewRun(t *testing.T) {
	e := newEnv(t)
	for round := 0; round < 50; round++ {
		event := fmt.Sprintf("%03d", 100+round)
		body := []byte(fmt.Sprintf(`{"station_id":"LEAK-01","event_id":%q,"serial_number":"CT-3000",
			"tested_at":"2026-11-20T10:00:00+07:00","result":"PASS","clip_file":null}`, event))

		res := e.fire(2, func(int) []byte { return body })

		codes := map[int]int{res[0].Status: 1}
		codes[res[1].Status]++
		if codes[201] != 1 || codes[200] != 1 {
			t.Fatalf("round %d: want one 201 and one 200, got %d and %d", round, res[0].Status, res[1].Status)
		}
		if id(res[0]) == 0 || id(res[0]) != id(res[1]) {
			t.Fatalf("round %d: both responses must carry the same reference id, got %d and %d", round, id(res[0]), id(res[1]))
		}
		if n := e.count("station_id='LEAK-01' AND event_id=$1", event); n != 1 {
			t.Fatalf("round %d: want exactly 1 row in DB, got %d", round, n)
		}
	}
}

func TestConcurrentBurst(t *testing.T) {
	e := newEnv(t)
	body := fixture(t, "new-run.json")
	res := e.fire(20, func(int) []byte { return body })

	created, ok := 0, 0
	for _, r := range res {
		switch r.Status {
		case 201:
			created++
		case 200:
			ok++
		default:
			t.Fatalf("unexpected status %d: %v", r.Status, r.Body)
		}
		if id(r) != id(res[0]) {
			t.Fatalf("all responses must share one id")
		}
	}
	if created != 1 || ok != 19 {
		t.Fatalf("want 1×201 + 19×200, got %d×201 + %d×200", created, ok)
	}
	if n := e.count("TRUE"); n != 1 {
		t.Fatalf("want 1 row, got %d", n)
	}
}

func TestConcurrentConflictingNewRun(t *testing.T) {
	e := newEnv(t)
	serials := []string{"CT-4001", "CT-4002"}
	res := e.fire(2, func(i int) []byte {
		return []byte(fmt.Sprintf(`{"station_id":"VIS-09","event_id":"001","serial_number":%q,
			"tested_at":"2026-11-20T10:00:00+07:00","result":"PASS","clip_file":null}`, serials[i]))
	})
	var winner string
	for i, r := range res {
		if r.Status == 201 {
			winner = serials[i]
		} else if r.Status != 409 {
			t.Fatalf("want 201/409, got %d", r.Status)
		}
	}
	if winner == "" {
		t.Fatalf("one request must win, got %d and %d", res[0].Status, res[1].Status)
	}
	if n := e.count("station_id='VIS-09' AND event_id='001' AND serial_number=$1", winner); n != 1 {
		t.Fatalf("DB must hold the winning payload (%s)", winner)
	}
	if n := e.count("TRUE"); n != 1 {
		t.Fatalf("want 1 row, got %d", n)
	}
}

func TestRetryThenConflictKeepsOriginal(t *testing.T) {
	e := newEnv(t)
	e.seed()
	originalID := e.runID("LEAK-01", "017")

	r := e.postRun(fixture(t, "retry.json"))
	if r.Status != 200 || id(r) != originalID {
		t.Fatalf("retry: want 200 with id %d, got %d id %d", originalID, r.Status, id(r))
	}
	if n := e.count("serial_number='CT-2048'"); n != 2 {
		t.Fatalf("after retry CT-2048 must have 2 runs, got %d", n)
	}

	r = e.postRun(fixture(t, "conflict.json"))
	if r.Status != 409 {
		t.Fatalf("conflict: want 409, got %d %v", r.Status, r.Body)
	}
	if id(r) != originalID {
		t.Fatalf("409 should point at the stored run %d, got %d", originalID, id(r))
	}

	var serial, result string
	var clip sql.NullString
	var testedAt time.Time
	err := e.store.DB().QueryRow(`SELECT serial_number, result, clip_file, tested_at FROM test_runs WHERE id=$1`, originalID).
		Scan(&serial, &result, &clip, &testedAt)
	if err != nil {
		t.Fatal(err)
	}
	if serial != "CT-2048" || result != "FAIL" || clip.String != "leak-017.mp4" ||
		!testedAt.Equal(time.Date(2026, 11, 20, 2, 12, 0, 0, time.UTC)) {
		t.Fatalf("original row changed: %s %s %s %s", serial, result, clip.String, testedAt)
	}
	if n := e.count("serial_number='CT-2050'"); n != 0 {
		t.Fatalf("CT-2050 must not exist in DB, found %d", n)
	}
	if n := e.count("TRUE"); n != 3 {
		t.Fatalf("total rows must stay 3, got %d", n)
	}

	if runs := e.search("CT-2050"); len(runs) != 0 {
		t.Fatalf("search CT-2050 must be empty, got %d", len(runs))
	}
	runs := e.search("CT-2048")
	if len(runs) != 2 || runs[0]["event_id"] != "018" || runs[1]["event_id"] != "017" {
		t.Fatalf("CT-2048 must list 018 then 017, got %v", runs)
	}
}

func TestEveryChangedFieldIsConflict(t *testing.T) {
	e := newEnv(t)
	base := map[string]any{"station_id": "LEAK-01", "event_id": "050", "serial_number": "CT-1",
		"tested_at": "2026-11-20T09:12:00+07:00", "result": "FAIL", "clip_file": "a.mp4"}
	post := func(m map[string]any) resp { b, _ := json.Marshal(m); return e.postRun(b) }
	if r := post(base); r.Status != 201 {
		t.Fatal(r.Status)
	}
	changes := map[string]any{"serial_number": "CT-2", "tested_at": "2026-11-20T09:13:00+07:00",
		"result": "PASS", "clip_file": nil}
	for field, v := range changes {
		m := map[string]any{}
		for k, x := range base {
			m[k] = x
		}
		m[field] = v
		if r := post(m); r.Status != 409 {
			t.Errorf("changing %s: want 409, got %d", field, r.Status)
		}
	}

	same := map[string]any{}
	for k, x := range base {
		same[k] = x
	}
	same["tested_at"] = "2026-11-20T02:12:00Z"
	if r := post(same); r.Status != 200 {
		t.Errorf("same instant in UTC: want 200, got %d", r.Status)
	}
	if n := e.count("TRUE"); n != 1 {
		t.Fatalf("want 1 row, got %d", n)
	}
}

func TestInvalidInputReturns400AndStoresNothing(t *testing.T) {
	e := newEnv(t)
	valid := `"station_id":"LEAK-01","event_id":"017","serial_number":"CT-2048","result":"PASS","clip_file":null`
	cases := map[string]string{
		"empty station":       `{"station_id":"","event_id":"017","serial_number":"CT-1","tested_at":"2026-11-20T09:12:00+07:00","result":"PASS"}`,
		"blank event":         `{"station_id":"LEAK-01","event_id":"  ","serial_number":"CT-1","tested_at":"2026-11-20T09:12:00+07:00","result":"PASS"}`,
		"missing serial":      `{"station_id":"LEAK-01","event_id":"017","tested_at":"2026-11-20T09:12:00+07:00","result":"PASS"}`,
		"numeric event id":    `{"station_id":"LEAK-01","event_id":17,"serial_number":"CT-1","tested_at":"2026-11-20T09:12:00+07:00","result":"PASS"}`,
		"time without zone":   `{` + valid + `,"tested_at":"2026-11-20T09:12:00"}`,
		"time not a time":     `{` + valid + `,"tested_at":"yesterday"}`,
		"lowercase result":    `{"station_id":"LEAK-01","event_id":"017","serial_number":"CT-1","tested_at":"2026-11-20T09:12:00+07:00","result":"pass"}`,
		"unknown result":      `{"station_id":"LEAK-01","event_id":"017","serial_number":"CT-1","tested_at":"2026-11-20T09:12:00+07:00","result":"ERROR"}`,
		"clip path traversal": `{"station_id":"LEAK-01","event_id":"017","serial_number":"CT-1","tested_at":"2026-11-20T09:12:00+07:00","result":"PASS","clip_file":"../x.mp4"}`,
		"clip empty string":   `{"station_id":"LEAK-01","event_id":"017","serial_number":"CT-1","tested_at":"2026-11-20T09:12:00+07:00","result":"PASS","clip_file":""}`,
		"not json":            `station=LEAK-01`,
		"array of runs":       `[{` + valid + `,"tested_at":"2026-11-20T09:12:00+07:00"}]`,
	}
	for name, body := range cases {
		r := e.postRun([]byte(body))
		if r.Status != 400 {
			t.Errorf("%s: want 400, got %d", name, r.Status)
			continue
		}
		if errs, _ := r.Body["errors"].([]any); len(errs) == 0 {
			t.Errorf("%s: 400 must explain why", name)
		}
	}
	if n := e.count("TRUE"); n != 0 {
		t.Fatalf("invalid requests must not store runs, found %d", n)
	}

	r := e.postRun([]byte(`{` + valid + `,"tested_at":"2026-11-20T09:12:00+07:00"}`))
	if r.Status != 201 {
		t.Fatalf("clip_file null must be accepted, got %d %v", r.Status, r.Body)
	}
	if run := r.Body["run"].(map[string]any); run["clip_status"] != "none" || run["clip_url"] != nil || run["event_id"] != "017" {
		t.Fatalf("unexpected stored run: %v", run)
	}
}

func TestNotesBoundToStationAndEvent(t *testing.T) {
	e := newEnv(t)
	e.seed()
	leak017 := e.runID("LEAK-01", "017")
	leak018 := e.runID("LEAK-01", "018")
	vis017 := e.runID("VIS-02", "017")

	path := func(id int64) string { return fmt.Sprintf("/api/test-runs/%d/notes", id) }
	notes := func(id int64) []any {
		r := e.do("GET", path(id), nil)
		if r.Status != 200 {
			t.Fatalf("list notes %d: %d", id, r.Status)
		}
		return r.Body["notes"].([]any)
	}

	before := time.Now().Add(-time.Minute)
	r := e.do("POST", path(leak017), []byte(`{"author":"สมชาย QA","body":"ตรวจคลิปแล้ว เครื่องแสดง FAIL"}`))
	if r.Status != 201 {
		t.Fatalf("add note: %d %v", r.Status, r.Body)
	}
	created, err := time.Parse(time.RFC3339Nano, r.Body["created_at"].(string))
	if err != nil || created.Before(before) {
		t.Fatalf("backend must stamp created_at, got %v", r.Body["created_at"])
	}

	if got := notes(leak018); len(got) != 0 {
		t.Fatalf("LEAK-01/018 must have no notes, got %v", got)
	}
	if got := notes(vis017); len(got) != 0 {
		t.Fatalf("VIS-02/017 must have no notes, got %v", got)
	}

	if r := e.do("POST", path(leak017), []byte(`{"author":"สุดา QA","body":"ยืนยันซ้ำ"}`)); r.Status != 201 {
		t.Fatal(r.Status)
	}
	got := notes(leak017)
	if len(got) != 2 || got[0].(map[string]any)["body"] != "ตรวจคลิปแล้ว เครื่องแสดง FAIL" ||
		got[1].(map[string]any)["author"] != "สุดา QA" {
		t.Fatalf("want both notes oldest first, got %v", got)
	}

	if run := e.do("GET", fmt.Sprintf("/api/test-runs/%d", leak017), nil); run.Body["result"] != "FAIL" {
		t.Fatalf("result must stay FAIL, got %v", run.Body["result"])
	}

	e.restart()
	if got := notes(leak017); len(got) != 2 {
		t.Fatalf("after restart want 2 notes, got %d", len(got))
	}
	if got := notes(vis017); len(got) != 0 {
		t.Fatalf("after restart VIS-02/017 must still have none")
	}

	// Validation and unknown run.
	if r := e.do("POST", path(leak017), []byte(`{"author":"","body":"x"}`)); r.Status != 400 {
		t.Errorf("empty author: want 400, got %d", r.Status)
	}
	if r := e.do("POST", path(999999), []byte(`{"author":"a","body":"x"}`)); r.Status != 404 {
		t.Errorf("unknown run: want 404, got %d", r.Status)
	}
}

func TestClipBoundToRun(t *testing.T) {
	e := newEnv(t)
	e.seed()

	runs := e.search("CT-2048")
	want := map[string]string{"018": "/clips/leak-018.mp4", "017": "/clips/leak-017.mp4"}
	for _, run := range runs {
		ev := run["event_id"].(string)
		if run["clip_url"] != want[ev] || run["clip_status"] != "available" {
			t.Fatalf("run %s: clip_url %v status %v", ev, run["clip_url"], run["clip_status"])
		}

		res, err := http.Get(e.server.URL + run["clip_url"].(string))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "video/mp4") {
			t.Fatalf("clip %s: status %d type %s", ev, res.StatusCode, res.Header.Get("Content-Type"))
		}
	}


	if r := e.search("CT-2049"); len(r) != 1 || r[0]["clip_status"] != "none" || r[0]["clip_url"] != nil {
		t.Fatalf("CT-2049 must have no clip: %v", r)
	}

	if r := e.postRun(fixture(t, "new-run.json")); r.Status != 201 {
		t.Fatal(r.Status)
	}
	if r := e.search("CT-2051"); r[0]["clip_status"] != "pending" {
		t.Fatalf("leak-019.mp4 is not in clips/ yet: want pending, got %v", r[0]["clip_status"])
	}
}

func TestSearchIsExactAndSorted(t *testing.T) {
	e := newEnv(t)
	e.seed()
	for _, s := range []string{"ct-2048", "CT-204", " CT-2048", "CT-2050"} {
		if r := e.search(s); len(r) != 0 {
			t.Errorf("search %q must be empty (exact match), got %d", s, len(r))
		}
	}

	e.postRun([]byte(`{"station_id":"LEAK-02","event_id":"001","serial_number":"CT-2048",
		"tested_at":"2026-11-20T02:15:00Z","result":"FAIL","clip_file":null}`))
	runs := e.search("CT-2048")
	var order []string
	for _, r := range runs {
		order = append(order, r["station_id"].(string)+"/"+r["event_id"].(string))
	}
	if strings.Join(order, ",") != "LEAK-01/018,LEAK-02/001,LEAK-01/017" {
		t.Fatalf("wrong order: %v", order)
	}
}
