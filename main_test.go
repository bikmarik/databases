package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
)

func TestSQLRoutesServeOnlyBundledScriptsAsUTF8Text(t *testing.T) {
	handler := (&database{}).routes()
	for _, tt := range []struct {
		path string
		body string
	}{
		{"/db/schema.sql", schemaSQL},
		{"/db/generate.sql", generateSQL},
	} {
		t.Run(tt.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if response.Code != http.StatusOK {
				t.Fatalf("GET %s returned %d, want 200", tt.path, response.Code)
			}
			if contentType := response.Header().Get("Content-Type"); contentType != "text/plain; charset=utf-8" {
				t.Errorf("Content-Type is %q, want UTF-8 plain text", contentType)
			}
			if response.Body.String() != tt.body {
				t.Error("response does not match the bundled SQL script")
			}
		})
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/db/private.sql", nil))
	if response.Code != http.StatusNotFound {
		t.Errorf("GET /db/private.sql returned %d, want 404", response.Code)
	}
}

func TestAllowedHostAcceptsOnlyLoopbackNamesForTheBoundPort(t *testing.T) {
	for _, tt := range []struct {
		host string
		port int
		want bool
	}{
		{"127.0.0.1:8080", 8080, true},
		{"localhost:8080", 8080, true},
		{"127.0.0.1:8081", 8080, false},
		{"example.test:8080", 8080, false},
		// Browsers omit the default port from the Host header.
		{"127.0.0.1", 80, true},
		{"localhost", 80, true},
		{"127.0.0.1:80", 80, true},
		{"127.0.0.1", 8080, false},
		{"example.test", 80, false},
	} {
		if got := allowedHost(tt.host, tt.port); got != tt.want {
			t.Errorf("allowedHost(%q, %d) = %v, want %v", tt.host, tt.port, got, tt.want)
		}
	}
}

func TestWritesRejectFieldsThatBelongToOtherForms(t *testing.T) {
	// The database is never reached: each request must fail while decoding.
	handler := (&database{}).routes()
	for _, tt := range []struct{ path, body string }{
		{"/api/equipment", `{"name":"Kit","category":"Audio","tag":"KIT-1","email":"a@example.test"}`},
		{"/api/equipment", `{"name":"Kit","category":"Audio","tag":"KIT-1","dueOn":"2030-01-01"}`},
		{"/api/members", `{"name":"Ann","email":"ann@example.test","tag":"KIT-1"}`},
		{"/api/loans", `{"equipmentId":1,"memberId":1,"dueOn":"2030-01-01","name":"Ann"}`},
	} {
		t.Run(tt.path+" "+tt.body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			func() {
				defer func() {
					if recover() != nil {
						t.Fatal("request reached the database instead of failing validation")
					}
				}()
				handler.ServeHTTP(response, req)
			}()
			if response.Code != http.StatusBadRequest {
				t.Fatalf("got %d, want 400: %s", response.Code, response.Body)
			}
		})
	}
}

func TestHomepageDisplaysSchemaImageWithoutSchemaLink(t *testing.T) {
	handler := (&database{}).routes()
	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(page.Body.String(), `src="/schema.svg"`) ||
		strings.Contains(page.Body.String(), `href="/schema.`) {
		t.Fatal("expected a schema image on the homepage without a schema link")
	}

	image := httptest.NewRecorder()
	handler.ServeHTTP(image, httptest.NewRequest(http.MethodGet, "/schema.svg", nil))
	if image.Code != http.StatusOK || image.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("GET /schema.svg returned %d and %q", image.Code, image.Header().Get("Content-Type"))
	}
}

func TestSchemaPageServesEmbeddedHTMLWithoutDatabase(t *testing.T) {
	handler := (&database{}).routes()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/schema.html", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET /schema.html returned %d, want 200", response.Code)
	}
	if contentType := response.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Errorf("Content-Type is %q, want HTML", contentType)
	}
}

func TestDeskWorkflow(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	path := postgresTestURL(t, ctx)
	db, err := openDatabase(ctx, path, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := db.routes()

	request := func(method, path, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		handler.ServeHTTP(recorder, req)
		return recorder
	}
	expect := func(code int, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := request(method, path, body)
		if recorder.Code != code {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, recorder.Code, code, recorder.Body)
		}
		return recorder
	}
	readDesk := func() desk {
		t.Helper()
		recorder := expect(200, "GET", "/api/desk", "")
		var state desk
		if err := json.Unmarshal(recorder.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		return state
	}

	page := expect(200, "GET", "/", "")
	script := expect(200, "GET", "/desk.js", "")
	expect(200, "GET", "/desk.css", "")
	if !bytes.Contains(page.Body.Bytes(), []byte("Lending Desk")) ||
		!bytes.Contains(script.Body.Bytes(), []byte("function checkout")) {
		t.Fatal("embedded GUI files did not contain the expected application")
	}

	create := func(path, body string) int64 {
		t.Helper()
		var result struct{ ID int64 }
		response := expect(200, "POST", path, body)
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.ID <= 0 {
			t.Fatalf("invalid create response: %s (%v)", response.Body, err)
		}
		return result.ID
	}
	initial := readDesk()
	if len(initial.Equipment) != 6 || len(initial.Members) != 3 || len(initial.Loans) != 3 {
		t.Fatalf("unexpected demo counts: %+v", initial)
	}
	memberID := create("/api/members", `{"name":"Test Member","email":"test@example.test"}`)
	memberPath := fmt.Sprintf("/api/members/%d", memberID)
	expect(409, "POST", "/api/members", `{"name":"Duplicate","email":"TEST@EXAMPLE.TEST"}`)
	expect(200, "PUT", memberPath, `{"name":"Test Updated","email":"test@example.test"}`)
	assetID := create("/api/equipment", `{"name":"Test Kit","category":"Audio","tag":"TEST-001"}`)
	assetPath := fmt.Sprintf("/api/equipment/%d", assetID)
	expect(409, "POST", "/api/equipment", `{"name":"Duplicate","category":"Audio","tag":"test-001"}`)
	expect(200, "PUT", assetPath, `{"name":"Updated Kit","category":"Audio","tag":"TEST-002"}`)
	loanForm := func(member int64, due string) string {
		return fmt.Sprintf(`{"equipmentId":%d,"memberId":%d,"dueOn":%q}`, assetID, member, due)
	}
	expect(400, "POST", "/api/loans", loanForm(memberID, "2026-02-30"))
	past := expect(400, "POST", "/api/loans", loanForm(memberID, "1900-01-01"))
	if !strings.Contains(past.Body.String(), "today or later") {
		t.Fatalf("past due-date message: %s", past.Body)
	}
	expect(409, "POST", "/api/loans", loanForm(100, "9999-12-31"))

	originReq := httptest.NewRequest("DELETE", assetPath, nil)
	originReq.Header.Set("Origin", "http://example.test")
	originResponse := httptest.NewRecorder()
	handler.ServeHTTP(originResponse, originReq)
	if originResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-origin write returned %d", originResponse.Code)
	}

	// Open a second connection so the constraint is tested across independent writers.
	other, err := openDatabase(ctx, path, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	checkout := loanForm(memberID, initial.Today)
	responses := make(chan int, 2)
	for _, writer := range []http.Handler{handler, other.routes()} {
		go func(writer http.Handler) {
			recorder := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(ctx, "POST", "/api/loans", strings.NewReader(checkout))
			req.Header.Set("Content-Type", "application/json")
			writer.ServeHTTP(recorder, req)
			responses <- recorder.Code
		}(writer)
	}
	counts := map[int]int{}
	counts[<-responses]++
	counts[<-responses]++
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatalf("simultaneous checkouts returned %v", counts)
	}

	var loanID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM loans WHERE equipment_id = $1", assetID).Scan(&loanID); err != nil {
		t.Fatal(err)
	}
	returnPath := fmt.Sprintf("/api/loans/%d/return", loanID)
	expect(409, "DELETE", assetPath, "")
	expect(409, "DELETE", memberPath, "")
	expect(200, "POST", returnPath, "")
	expect(404, "POST", returnPath, "")
	expect(409, "DELETE", assetPath, "")
	tempAsset := create("/api/equipment", `{"name":"Temporary","category":"Audio","tag":"TEMP"}`)
	tempAssetPath := fmt.Sprintf("/api/equipment/%d", tempAsset)
	expect(200, "DELETE", tempAssetPath, "")
	expect(404, "DELETE", tempAssetPath, "")
	tempMember := create("/api/members", `{"name":"Temporary","email":"temp@example.test"}`)
	expect(200, "DELETE", fmt.Sprintf("/api/members/%d", tempMember), "")

	reopened, err := openDatabase(ctx, path, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	state, err := reopened.snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Equipment) != 7 || len(state.Members) != 4 || len(state.Loans) != 4 {
		t.Fatalf("unexpected counts after reopening: %+v", state)
	}
	for _, asset := range state.Equipment {
		if asset.ID == assetID && (asset.Name != "Updated Kit" || asset.Status != "Available") {
			t.Fatalf("unexpected saved asset: %+v", asset)
		}
	}
	for _, record := range state.Loans {
		if record.ID == loanID && (record.Member != "Test Updated" || record.Status != "Returned") {
			t.Fatalf("unexpected saved loan: %+v", record)
		}
	}
}

func TestLendingTimezoneReplacesAnyTimezoneInTheConnectionString(t *testing.T) {
	for _, dsn := range []string{
		"postgres://lendingdesk@localhost/lendingdesk?sslmode=disable&timezone=Etc/GMT%2B12",
		"host=localhost dbname=lendingdesk sslmode=disable TimeZone=Etc/GMT+12",
	} {
		config, err := databaseConfig(dsn, "Pacific/Kiritimati")
		if err != nil {
			t.Fatal(err)
		}
		zones := map[string]string{}
		for key, value := range config.Runtime {
			if strings.EqualFold(key, "timezone") {
				zones[key] = value
			}
		}
		if len(zones) != 1 || zones["TimeZone"] != "Pacific/Kiritimati" {
			t.Errorf("%s: time zone parameters %v, want only TimeZone=Pacific/Kiritimati", dsn, zones)
		}
	}
}

func TestTimezoneDecidesTheDeskDate(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	path := postgresTestURL(t, ctx)
	// These zones are 26 hours apart, so their dates differ at every moment.
	ahead, err := openDatabase(ctx, path, "Pacific/Kiritimati", false)
	if err != nil {
		t.Fatal(err)
	}
	defer ahead.Close()
	behind, err := openDatabase(ctx, path, "Etc/GMT+12", false)
	if err != nil {
		t.Fatal(err)
	}
	defer behind.Close()

	if _, err := ahead.ExecContext(ctx, `
		WITH item AS (INSERT INTO equipment (name, category, tag) VALUES ('Kit', 'Audio', 'TZ-1') RETURNING id),
		     person AS (INSERT INTO members (name, email) VALUES ('Ann', 'ann@example.test') RETURNING id)
		INSERT INTO loans (equipment_id, member_id, due_on)
		SELECT item.id, person.id, CURRENT_DATE FROM item, person`); err != nil {
		t.Fatal(err)
	}
	early, err := ahead.snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	late, err := behind.snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if early.Today <= late.Today {
		t.Fatalf("UTC+14 date %s is not after UTC-12 date %s", early.Today, late.Today)
	}
	if got := early.Loans[0].CheckedOutOn; got != early.Today {
		t.Fatalf("checkout dated %s, want the configured zone's date %s", got, early.Today)
	}

	// Moving the desk to a zone further west must not block returning a loan whose checkout
	// date is still in that zone's future.
	var loanID int64
	if err := behind.QueryRowContext(ctx, "SELECT id FROM loans").Scan(&loanID); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("/api/loans/%d/return", loanID), nil)
	response := httptest.NewRecorder()
	behind.routes().ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("return after moving the zone west: got %d: %s", response.Code, response.Body)
	}

	if invalid, err := openDatabase(ctx, path, "Not/AZone", false); err == nil {
		invalid.Close()
		t.Fatal("an unknown time zone was accepted")
	}
}

// textConstraints lists the text-column check constraints with NOT VALID removed, so a migrated
// schema can be compared with a new one.
func textConstraints(t *testing.T, ctx context.Context, db *database) map[string]string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `
		SELECT conname, replace(pg_get_constraintdef(oid), ' NOT VALID', '')
		FROM pg_constraint
		WHERE contype = 'c' AND conrelid IN ('equipment'::regclass, 'members'::regclass)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	result := make(map[string]string)
	for rows.Next() {
		var name, definition string
		if err := rows.Scan(&name, &definition); err != nil {
			t.Fatal(err)
		}
		result[name] = definition
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSchemaRejectsPaddedOrMultilineText(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := openDatabase(ctx, postgresTestURL(t, ctx), "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, tt := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO equipment (name, category, tag) VALUES ($1, $2, $3)", []any{" Kit", "Audio", "PAD-1"}},
		{"INSERT INTO equipment (name, category, tag) VALUES ($1, $2, $3)", []any{"Kit", "Audio", "PAD-2\t"}},
		{"INSERT INTO equipment (name, category, tag) VALUES ($1, $2, $3)", []any{"Kit", "Au\ndio", "PAD-3"}},
		{"INSERT INTO members (name, email) VALUES ($1, $2)", []any{"Ann", " ann@example.test"}},
		{"INSERT INTO members (name, email) VALUES ($1, $2)", []any{"Ann\r", "ann@example.test"}},
	} {
		var problem *pq.Error
		if _, err := db.ExecContext(ctx, tt.query, tt.args...); !errors.As(err, &problem) || problem.Code != "23514" {
			t.Errorf("%q was not rejected by a check constraint: %v", tt.args, err)
		}
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO equipment (name, category, tag) VALUES ('Kit', 'Audio', 'OK-1')"); err != nil {
		t.Fatalf("valid equipment rejected: %v", err)
	}
}

func TestSnapshotRestoreMigratesToTheCurrentSchema(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	fresh, err := openDatabase(ctx, postgresTestURL(t, ctx), "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	want := textConstraints(t, ctx, fresh)

	path := postgresTestURL(t, ctx)
	snapshot, err := os.ReadFile("db/snapshot.sql")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("postgres", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.ExecContext(ctx, string(snapshot)); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}

	db, err := openDatabase(ctx, path, "", false)
	if err != nil {
		t.Fatalf("open restored snapshot: %v", err)
	}
	defer db.Close()
	var version int
	if err := db.QueryRowContext(ctx, "SELECT MAX(version) FROM lendingdesk_schema").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("restored snapshot is at schema version %d, want %d", version, schemaVersion)
	}
	state, err := db.snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Equipment) != 6 || len(state.Members) != 3 || len(state.Loans) != 3 {
		t.Fatalf("restored records changed: %d items, %d members, %d loans",
			len(state.Equipment), len(state.Members), len(state.Loans))
	}
	if got := textConstraints(t, ctx, db); !reflect.DeepEqual(got, want) {
		t.Fatalf("migrated constraints differ from a new database:\n got %v\nwant %v", got, want)
	}
}

func postgresTestURL(t *testing.T, ctx context.Context) string {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		// CI sets REQUIRE_TEST_DB so the integration tests can't pass by skipping.
		if os.Getenv("REQUIRE_TEST_DB") != "" {
			t.Fatal("REQUIRE_TEST_DB is set but TEST_DATABASE_URL is empty")
		}
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	target, err := url.Parse(dsn)
	if err != nil || (target.Scheme != "postgres" && target.Scheme != "postgresql") {
		t.Fatal("TEST_DATABASE_URL must be a PostgreSQL connection URL")
	}
	conn, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("lendingdesk_test_%x", suffix)
	if _, err := conn.ExecContext(ctx, "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.ExecContext(ctx, "DROP SCHEMA "+name+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	query := target.Query()
	query.Set("search_path", name)
	target.RawQuery = query.Encode()
	return target.String()
}
