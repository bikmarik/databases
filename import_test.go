package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func legacyFixture(t *testing.T, ctx context.Context) string {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 is required to exercise the legacy import")
	}
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	out, err := exec.CommandContext(ctx, "sqlite3", "-batch", "-bail", "-init", "/dev/null", path, `
		CREATE TABLE equipment (id INTEGER, name TEXT, category TEXT, tag TEXT);
		CREATE TABLE members (id INTEGER, name TEXT, email TEXT);
		CREATE TABLE loans (id INTEGER, equipment_id INTEGER, member_id INTEGER,
		    checked_out_on TEXT, due_on TEXT, returned_on TEXT);
		INSERT INTO equipment VALUES (42, 'Caméra "A"', 'Camera', 'CAM-042');
		INSERT INTO members VALUES (51, 'O''Connor', 'member@example.test');
		INSERT INTO loans VALUES (63, 42, 51, '2026-10-01', '2026-10-10', '2026-10-09');
		INSERT INTO loans VALUES (72, 42, 51, '2026-11-01', '9999-12-31', NULL);
	`).CombinedOutput()
	if err != nil {
		t.Fatalf("create legacy fixture: %v: %s", err, out)
	}
	return path
}

func TestReadSQLite(t *testing.T) {
	ctx := t.Context()
	data, err := readSQLite(ctx, legacyFixture(t, ctx))
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Equipment) != 1 || data.Equipment[0].ID != 42 ||
		data.Equipment[0].Name != `Caméra "A"` || len(data.Members) != 1 ||
		data.Members[0].Name != "O'Connor" || len(data.Loans) != 2 {
		t.Fatalf("unexpected SQLite export: %+v", data)
	}
	for _, record := range data.Loans {
		if record.EquipmentID != 42 || record.MemberID != 51 {
			t.Fatalf("unexpected foreign keys: %+v", record)
		}
		switch record.ID {
		case 63:
			if record.ReturnedOn == nil || *record.ReturnedOn != "2026-10-09" {
				t.Fatalf("unexpected returned date for loan %d", record.ID)
			}
		case 72:
			if record.ReturnedOn != nil {
				t.Fatalf("unexpected return for loan %d", record.ID)
			}
		default:
			t.Fatalf("unexpected loan ID %d", record.ID)
		}
	}
}

func TestImportSQLite(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	dsn := postgresTestURL(t, ctx)
	path := legacyFixture(t, ctx)
	db, err := openDatabase(ctx, dsn, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.importSQLite(ctx, path); err != nil {
		t.Fatal(err)
	}
	if err := db.importSQLite(ctx, path); err == nil {
		t.Fatal("second import overwrote populated tables")
	}
	state, err := db.snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Equipment) != 1 || state.Equipment[0].ID != 42 ||
		len(state.Members) != 1 || state.Members[0].ID != 51 || state.Members[0].OpenLoans != 1 ||
		len(state.Loans) != 2 || state.Loans[0].ID != 72 || state.Loans[1].ReturnedOn != "2026-10-09" {
		t.Fatalf("unexpected imported data: %+v", state)
	}
	var id int64
	if err := db.QueryRowContext(ctx, `
		INSERT INTO equipment (name, category, tag) VALUES ('Test', 'Camera', 'TEST') RETURNING id
	`).Scan(&id); err != nil || id != 43 {
		t.Fatalf("next equipment ID: %d, %v", id, err)
	}
}
