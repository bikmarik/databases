package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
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

	if invalid, err := openDatabase(ctx, path, "Not/AZone", false); err == nil {
		invalid.Close()
		t.Fatal("an unknown time zone was accepted")
	}
}

func postgresTestURL(t *testing.T, ctx context.Context) string {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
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
