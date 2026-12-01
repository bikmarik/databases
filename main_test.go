package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeskWorkflow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workflow.sqlite")
	db, err := openDatabase(path, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.close() })
	handler := db.routes()

	request := func(method, path, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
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
	script := expect(200, "GET", "/app.js", "")
	expect(200, "GET", "/style.css", "")
	if !bytes.Contains(page.Body.Bytes(), []byte("Lending Desk")) ||
		!bytes.Contains(script.Body.Bytes(), []byte("function checkout")) {
		t.Fatal("embedded GUI files did not contain the expected application")
	}

	initial := readDesk()
	if len(initial.Equipment) != 6 || len(initial.Members) != 3 || len(initial.Loans) != 3 {
		t.Fatalf("unexpected demo counts: %+v", initial)
	}
	expect(200, "POST", "/api/members", `{"name":"Test Member","email":"test@example.test"}`)
	expect(409, "POST", "/api/members", `{"name":"Duplicate","email":"TEST@EXAMPLE.TEST"}`)
	expect(200, "PUT", "/api/members/4", `{"name":"Test Updated","email":"test@example.test"}`)
	expect(200, "POST", "/api/equipment", `{"name":"Test Kit","category":"Audio","tag":"TEST-001"}`)
	expect(409, "POST", "/api/equipment", `{"name":"Duplicate","category":"Audio","tag":"test-001"}`)
	expect(200, "PUT", "/api/equipment/7", `{"name":"Updated Kit","category":"Audio","tag":"TEST-002"}`)
	expect(400, "POST", "/api/loans", `{"equipmentId":7,"memberId":4,"dueOn":"2026-02-30"}`)
	expect(400, "POST", "/api/loans", `{"equipmentId":7,"memberId":4,"dueOn":"1900-01-01"}`)
	expect(409, "POST", "/api/loans", `{"equipmentId":7,"memberId":100,"dueOn":"9999-12-31"}`)

	originReq := httptest.NewRequest("DELETE", "/api/equipment/7", nil)
	originReq.Header.Set("Origin", "http://example.test")
	originResponse := httptest.NewRecorder()
	handler.ServeHTTP(originResponse, originReq)
	if originResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-origin write returned %d", originResponse.Code)
	}

	// Open a second connection so the constraint is tested across independent writers.
	other, err := openDatabase(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer other.close()
	checkout := `{"equipmentId":7,"memberId":4,"dueOn":"9999-12-31"}`
	responses := make(chan int, 2)
	for _, writer := range []http.Handler{handler, other.routes()} {
		go func(writer http.Handler) {
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/api/loans", strings.NewReader(checkout))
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

	expect(409, "DELETE", "/api/equipment/7", "")
	expect(409, "DELETE", "/api/members/4", "")
	expect(200, "POST", "/api/loans/4/return", "")
	expect(404, "POST", "/api/loans/4/return", "")
	expect(409, "DELETE", "/api/equipment/7", "")
	expect(200, "POST", "/api/equipment", `{"name":"Temporary","category":"Audio","tag":"TEMP"}`)
	expect(200, "DELETE", "/api/equipment/8", "")
	expect(404, "DELETE", "/api/equipment/8", "")
	expect(200, "POST", "/api/members", `{"name":"Temporary","email":"temp@example.test"}`)
	expect(200, "DELETE", "/api/members/5", "")

	reopened, err := openDatabase(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	state, err := reopened.snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Equipment) != 7 || len(state.Members) != 4 || len(state.Loans) != 4 {
		t.Fatalf("unexpected counts after reopening: %+v", state)
	}
	for _, asset := range state.Equipment {
		if asset.ID == 7 && (asset.Name != "Updated Kit" || asset.Status != "Available") {
			t.Fatalf("unexpected saved asset: %+v", asset)
		}
	}
	for _, record := range state.Loans {
		if record.ID == 4 && (record.Member != "Test Updated" || record.Status != "Returned") {
			t.Fatalf("unexpected saved loan: %+v", record)
		}
	}
	integrity, err := reopened.query("PRAGMA integrity_check")
	if err != nil || len(integrity) != 1 || integrity[0][0] != "ok" {
		t.Fatalf("SQLite integrity check: %v, %v", integrity, err)
	}
	violations, err := reopened.query("PRAGMA foreign_key_check")
	if err != nil || len(violations) != 0 {
		t.Fatalf("SQLite foreign key check: %v, %v", violations, err)
	}
}
