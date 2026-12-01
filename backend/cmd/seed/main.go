package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http/httptest"
	"os"

	"github.com/connected-tech/qa-test-runs/internal/api"
	"github.com/connected-tech/qa-test-runs/internal/config"
	"github.com/connected-tech/qa-test-runs/internal/store"
)

func main() {
	reset := flag.Bool("reset", false, "delete all test runs and notes before seeding")
	flag.Parse()
	path := "../fixtures/seed.json"
	if flag.NArg() > 0 {
		path = flag.Arg(0)
	}

	ctx := context.Background()
	st, err := store.Open(ctx, config.DatabaseURL())
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	if *reset {
		if err := st.Reset(ctx); err != nil {
			log.Fatalf("reset: %v", err)
		}
		fmt.Println("reset: all test runs and notes deleted")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		log.Fatalf("%s must be a JSON array of test runs: %v", path, err)
	}

	handler := (&api.Server{Store: st}).Routes()
	failed := false
	for _, item := range items {
		req := httptest.NewRequest("POST", "/api/test-runs", bytes.NewReader(item))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var out struct {
			Status string `json:"status"`
			ID     int64  `json:"id"`
			Run    struct {
				StationID    string `json:"station_id"`
				EventID      string `json:"event_id"`
				SerialNumber string `json:"serial_number"`
				Result       string `json:"result"`
			} `json:"run"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code == 200 || rec.Code == 201 {
			fmt.Printf("%d %-9s id=%d  %s / %s  %s  %s\n", rec.Code, out.Status, out.ID,
				out.Run.StationID, out.Run.EventID, out.Run.SerialNumber, out.Run.Result)
		} else {
			fmt.Printf("%d %s", rec.Code, rec.Body.String())
		}
		if rec.Code != 200 && rec.Code != 201 {
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
	fmt.Printf("seeded %d runs from %s\n", len(items), path)
}
