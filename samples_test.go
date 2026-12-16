package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestNewDeskStartsEmptyAndEachSampleReplacesAllThreeRegisters(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := openDatabase(ctx, postgresTestURL(t, ctx), false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	state, err := db.snapshot(ctx)
	if err != nil || len(state.Equipment)+len(state.Members)+len(state.Loans) != 0 {
		t.Fatalf("new desk: %+v, %v", state, err)
	}

	scripts, err := sampleFiles.ReadDir("db/samples")
	if err != nil || len(scripts) != 10 {
		t.Fatalf("expected ten samples, got %d: %v", len(scripts), err)
	}
	for i, entry := range scripts {
		t.Run(entry.Name(), func(t *testing.T) {
			script, err := sampleFiles.ReadFile("db/samples/" + entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			if err := db.loadSample(ctx, string(script), i > 0); err != nil {
				t.Fatal(err)
			}
			current, err := db.snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(current.Equipment) < 5 || len(current.Members) < 3 || len(current.Loans) < 3 {
				t.Fatalf("incomplete sample: %+v", current)
			}
			for _, item := range current.Equipment {
				if !strings.Contains(string(script), item.Tag) {
					t.Fatalf("unexpected equipment %s", item.Tag)
				}
			}
			for _, person := range current.Members {
				if !strings.Contains(string(script), person.Email) {
					t.Fatalf("unexpected member %s", person.Email)
				}
			}
			statuses := make(map[string]bool)
			for _, record := range current.Loans {
				statuses[record.Status] = true
			}
			if !statuses["On loan"] || !statuses["Overdue"] || !statuses["Returned"] {
				t.Fatalf("missing loan statuses: %v", statuses)
			}
		})
	}
}

func TestGenerateDatasetRequiresConfirmationAndRollsBackInvalidReplacement(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := openDatabase(ctx, postgresTestURL(t, ctx), false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := db.routes()
	// Exercise the same HTTP response and replacement confirmation as the browser.
	post := func(body string, want int) string {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/dataset", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("got %d, want %d: %s", rec.Code, want, rec.Body)
		}
		var name string
		if want == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &name); err != nil || name == "" {
				t.Fatalf("invalid sample name: %s", rec.Body)
			}
		}
		return name
	}
	post(`{"replace":"yes"}`, http.StatusBadRequest)
	first := post(`{}`, http.StatusOK)
	before, err := db.snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	post(`{}`, http.StatusConflict)
	// The invalid foreign key must undo the preceding deletes as well.
	if err := db.loadSample(ctx, "INSERT INTO loans (equipment_id, member_id, due_on) VALUES (-1, -1, CURRENT_DATE)", true); err == nil || errors.Is(err, errDeskPopulated) {
		t.Fatalf("expected a failed replacement: %v", err)
	}
	after, err := db.snapshot(ctx)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("failed or unconfirmed replacement changed the data: %v", err)
	}
	if next := post(`{"replace":true,"previous":"`+first+`"}`, http.StatusOK); next == first {
		t.Fatalf("repeated preset %s", first)
	}
}
