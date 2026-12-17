package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// holdMembersLock starts a transaction that holds ROW EXCLUSIVE on members, as an
// in-progress member insert or delete does, and rolls it back when the test ends.
func holdMembersLock(t *testing.T, ctx context.Context, db *database) *sql.Tx {
	t.Helper()
	blocker, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = blocker.Rollback() })
	if _, err := blocker.ExecContext(ctx, "LOCK TABLE members IN ROW EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	return blocker
}

func TestDatasetReplacementDoesNotDeadlockWithOtherWriters(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := openDatabase(ctx, postgresTestURL(t, ctx), "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	blocker := holdMembersLock(t, ctx, db)

	done := make(chan error, 1)
	go func() { done <- db.loadSample(ctx, sampleThemes()[0], true) }()

	// A replacement that queues for members while holding equipment sets up the deadlock.
	// One that never waits while holding a lock never shows up here, so stop looking after 2s.
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var queued bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM pg_locks WHERE NOT granted AND relation = 'members'::regclass)`).Scan(&queued); err != nil {
			t.Fatal(err)
		}
		if queued {
			break
		}
	}
	// The other writer now needs equipment, as a checkout's foreign-key check does.
	if _, err := blocker.ExecContext(ctx, "LOCK TABLE equipment IN ROW SHARE MODE"); err != nil {
		t.Fatalf("other writer failed: %v", err)
	}
	if err := blocker.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("replacement failed: %v", err)
	}
}

func TestDatasetReplacementReportsBusyWhenWritersKeepTheTablesLocked(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := openDatabase(ctx, postgresTestURL(t, ctx), "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	holdMembersLock(t, ctx, db)
	defer func(wait time.Duration) { sampleLockWait = wait }(sampleLockWait)
	sampleLockWait = 200 * time.Millisecond

	requestCtx, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	req := httptest.NewRequestWithContext(requestCtx, http.MethodPost, "/api/dataset", strings.NewReader(`{"replace":true}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	db.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("got %d with Retry-After %q, want 503 with Retry-After: %s",
			rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
}

func TestNewDeskStartsEmptyAndEachSampleReplacesAllThreeRegisters(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := openDatabase(ctx, postgresTestURL(t, ctx), "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	state, err := db.snapshot(ctx)
	if err != nil || len(state.Equipment)+len(state.Members)+len(state.Loans) != 0 {
		t.Fatalf("new desk: %+v, %v", state, err)
	}

	themes := sampleThemes()
	if len(themes) != 10 {
		t.Fatalf("expected ten themes, got %d", len(themes))
	}
	for i, theme := range themes {
		t.Run(theme.name, func(t *testing.T) {
			if err := db.loadSample(ctx, theme, i > 0); err != nil {
				t.Fatal(err)
			}
			current, err := db.snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(current.Equipment) != len(theme.items) || len(current.Members) != 3 || len(current.Loans) != 3 {
				t.Fatalf("incomplete sample: %+v", current)
			}
			for _, item := range current.Equipment {
				if item.Category != theme.category || !strings.HasPrefix(item.Tag, strings.ToUpper(theme.name)+"-") {
					t.Fatalf("unexpected equipment %s", item.Tag)
				}
			}
			for _, person := range current.Members {
				if person.Email != strings.ReplaceAll(strings.ToLower(person.Name), " ", ".")+"@example.test" {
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
	db, err := openDatabase(ctx, postgresTestURL(t, ctx), "", false)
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
	// An oversized category violates the schema and must roll back the preceding deletes.
	invalid := sampleThemes()[0]
	invalid.category = strings.Repeat("X", 61)
	if err := db.loadSample(ctx, invalid, true); err == nil || errors.Is(err, errDeskPopulated) {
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
