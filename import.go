package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
)

type legacyDesk struct {
	Equipment []struct {
		ID       int64
		Name     string
		Category string
		Tag      string
	}
	Members []struct {
		ID    int64
		Name  string
		Email string
	}
	Loans []struct {
		ID           int64
		EquipmentID  int64
		MemberID     int64
		CheckedOutOn string
		DueOn        string
		ReturnedOn   *string
	}
}

// readSQLite exports the legacy tables in one read-only SQLite statement.
func readSQLite(ctx context.Context, path string) (legacyDesk, error) {
	var data legacyDesk
	path, err := filepath.Abs(path)
	if err != nil {
		return data, err
	}
	cmd := exec.CommandContext(ctx, "sqlite3", "-batch", "-bail", "-readonly", "-init", "/dev/null", "-list", "-noheader", path, `
		SELECT json_object(
		    'equipment', (SELECT json_group_array(json_object(
		        'id', id, 'name', name, 'category', category, 'tag', tag)) FROM equipment),
		    'members', (SELECT json_group_array(json_object(
		        'id', id, 'name', name, 'email', email)) FROM members),
		    'loans', (SELECT json_group_array(json_object(
		        'id', id, 'equipmentId', equipment_id, 'memberId', member_id,
		        'checkedOutOn', checked_out_on, 'dueOn', due_on, 'returnedOn', returned_on)) FROM loans)
		)`)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return data, fmt.Errorf("read legacy database using sqlite3: %w %s", err, stderr.String())
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return data, fmt.Errorf("decode legacy database: %w", err)
	}
	return data, nil
}

// importSQLite copies records and resets identities as one PostgreSQL transaction.
func (db *database) importSQLite(ctx context.Context, path string) error {
	data, err := readSQLite(ctx, path)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "LOCK TABLE equipment, members, loans IN ACCESS EXCLUSIVE MODE"); err != nil {
		return err
	}
	var hasRecords bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM equipment)
		    OR EXISTS (SELECT 1 FROM members)
		    OR EXISTS (SELECT 1 FROM loans)
	`).Scan(&hasRecords); err != nil {
		return err
	}
	if hasRecords {
		return fmt.Errorf("SQLite import requires empty equipment, members, and loans tables")
	}

	var maxEquipment, maxMember, maxLoan int64
	for _, item := range data.Equipment {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO equipment (id, name, category, tag) VALUES ($1, $2, $3, $4)
		`, item.ID, item.Name, item.Category, item.Tag); err != nil {
			return fmt.Errorf("import equipment %d: %w", item.ID, err)
		}
		maxEquipment = max(maxEquipment, item.ID)
	}
	for _, person := range data.Members {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO members (id, name, email) VALUES ($1, $2, $3)
		`, person.ID, person.Name, person.Email); err != nil {
			return fmt.Errorf("import member %d: %w", person.ID, err)
		}
		maxMember = max(maxMember, person.ID)
	}
	for _, record := range data.Loans {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loans (id, equipment_id, member_id, checked_out_on, due_on, returned_on)
			VALUES ($1, $2, $3, $4::text::date, $5::text::date, $6::text::date)
		`, record.ID, record.EquipmentID, record.MemberID, record.CheckedOutOn, record.DueOn, record.ReturnedOn); err != nil {
			return fmt.Errorf("import loan %d: %w", record.ID, err)
		}
		maxLoan = max(maxLoan, record.ID)
	}

	for _, table := range []struct {
		name  string
		maxID int64
	}{
		{"equipment", maxEquipment}, {"members", maxMember}, {"loans", maxLoan},
	} {
		if table.maxID == math.MaxInt64 {
			return fmt.Errorf("cannot import %s: ID sequence is exhausted", table.name)
		}
		query := fmt.Sprintf("ALTER TABLE %s ALTER COLUMN id RESTART WITH %d", table.name, table.maxID+1)
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("restart %s identity: %w", table.name, err)
		}
	}
	return tx.Commit()
}
