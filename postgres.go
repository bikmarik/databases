package main

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"

	"github.com/lib/pq"
)

//go:embed db/schema.sql
var schemaSQL string

type database struct {
	*sql.DB
}

// openDatabase connects and prepares the schema. A non-empty timezone (an IANA name such as
// Europe/Moscow) sets the session zone on every connection, which decides CURRENT_DATE and
// so today's date, overdue status and loan dates; empty keeps the server's setting.
func openDatabase(ctx context.Context, dsn, timezone string, demo bool) (*database, error) {
	config, err := databaseConfig(dsn, timezone)
	if err != nil {
		return nil, err
	}
	connector, err := pq.NewConnectorConfig(config)
	if err != nil {
		return nil, err
	}
	conn := sql.OpenDB(connector)
	conn.SetMaxOpenConns(8)

	if err := initializeDatabase(ctx, conn, demo); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &database{conn}, nil
}

// databaseConfig parses dsn, in URL or key=value form, and applies the optional time zone.
func databaseConfig(dsn, timezone string) (pq.Config, error) {
	config, err := pq.NewConfig(dsn)
	if err != nil || timezone == "" {
		return config, err
	}
	if config.Runtime == nil {
		config.Runtime = make(map[string]string)
	}
	// PostgreSQL parameter names ignore case, and a second spelling from the connection string
	// would make the zone depend on map order, so LENDING_TIMEZONE replaces every spelling.
	for key := range config.Runtime {
		if strings.EqualFold(key, "timezone") {
			delete(config.Runtime, key)
		}
	}
	// Sent in the startup packet, so PostgreSQL rejects an unknown zone at connect time.
	config.Runtime["TimeZone"] = timezone
	return config, nil
}

// schemaVersion is the lendingdesk_schema version this build creates and migrates to.
const schemaVersion = 2

// migrateToVersion2 replaces version 1's trim-based text checks, which accepted padded values
// and line breaks, with the checks in db/schema.sql. NOT VALID leaves existing rows alone, so
// startup never fails on old data, but any later UPDATE of such a row must satisfy the check.
// It stays in Go rather than a new SQL file because the Docker build copies a fixed file list.
const migrateToVersion2 = `
ALTER TABLE equipment
    DROP CONSTRAINT IF EXISTS equipment_name_check,
    DROP CONSTRAINT IF EXISTS equipment_category_check,
    DROP CONSTRAINT IF EXISTS equipment_tag_check,
    ADD CONSTRAINT equipment_name_valid CHECK (
        length(name) BETWEEN 1 AND 100 AND name !~ '^[[:space:]]|[[:space:]]$|[\r\n]') NOT VALID,
    ADD CONSTRAINT equipment_category_valid CHECK (
        length(category) BETWEEN 1 AND 60 AND category !~ '^[[:space:]]|[[:space:]]$|[\r\n]') NOT VALID,
    ADD CONSTRAINT equipment_tag_valid CHECK (
        length(tag) BETWEEN 1 AND 32 AND tag !~ '^[[:space:]]|[[:space:]]$|[\r\n]') NOT VALID;
ALTER TABLE members
    DROP CONSTRAINT IF EXISTS members_name_check,
    DROP CONSTRAINT IF EXISTS members_email_check,
    ADD CONSTRAINT members_name_valid CHECK (
        length(name) BETWEEN 1 AND 100 AND name !~ '^[[:space:]]|[[:space:]]$|[\r\n]') NOT VALID,
    ADD CONSTRAINT members_email_valid CHECK (
        length(email) BETWEEN 1 AND 254 AND email !~ '^[[:space:]]|[[:space:]]$|[\r\n]') NOT VALID;
`

func initializeDatabase(ctx context.Context, conn *sql.DB, demo bool) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Serialize setup across processes. The lock is released on commit or rollback.
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1076201644, 1)"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS lendingdesk_schema (version INTEGER PRIMARY KEY)
	`); err != nil {
		return err
	}

	var version int
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM lendingdesk_schema").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
			return fmt.Errorf("create lending tables: %w", err)
		}
		if demo {
			if err := chooseSample("").generate(ctx, tx); err != nil {
				return fmt.Errorf("seed demo records: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO lendingdesk_schema VALUES ($1)", schemaVersion); err != nil {
			return err
		}
	case 1:
		if _, err := tx.ExecContext(ctx, migrateToVersion2); err != nil {
			return fmt.Errorf("migrate to schema version 2: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO lendingdesk_schema VALUES (2)"); err != nil {
			return err
		}
	case schemaVersion:
	default:
		return fmt.Errorf("unsupported Lending Desk schema version %d", version)
	}
	return tx.Commit()
}

// deskHasRecords checks all three registers inside the caller's transaction.
func deskHasRecords(ctx context.Context, tx *sql.Tx) (bool, error) {
	var populated bool
	err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM equipment)
		    OR EXISTS (SELECT 1 FROM members)
		    OR EXISTS (SELECT 1 FROM loans)
	`).Scan(&populated)
	return populated, err
}

// snapshot reads all three views from one consistent PostgreSQL snapshot.
func (db *database) snapshot(ctx context.Context) (desk, error) {
	state := desk{
		Equipment: make([]equipment, 0), Members: make([]member, 0), Loans: make([]loan, 0),
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return state, err
	}
	defer tx.Rollback()

	if err := tx.QueryRowContext(ctx, "SELECT to_char(CURRENT_DATE, 'YYYY-MM-DD')").Scan(&state.Today); err != nil {
		return state, err
	}
	state.Equipment, err = readRows(ctx, tx, `
		SELECT e.id, e.name, e.category, e.tag, CASE
		    WHEN l.id IS NULL THEN 'Available'
		    WHEN l.due_on < CURRENT_DATE THEN 'Overdue'
		    ELSE 'On loan' END
		FROM equipment AS e
		LEFT JOIN loans AS l ON l.equipment_id = e.id AND l.returned_on IS NULL
		ORDER BY lower(e.name COLLATE "C"), e.id`, func(rows *sql.Rows, item *equipment) error {
		return rows.Scan(&item.ID, &item.Name, &item.Category, &item.Tag, &item.Status)
	})
	if err != nil {
		return state, err
	}
	state.Members, err = readRows(ctx, tx, `
		SELECT m.id, m.name, m.email, COUNT(l.id)
		FROM members AS m
		LEFT JOIN loans AS l ON l.member_id = m.id AND l.returned_on IS NULL
		GROUP BY m.id
		ORDER BY lower(m.name COLLATE "C"), m.id`, func(rows *sql.Rows, person *member) error {
		return rows.Scan(&person.ID, &person.Name, &person.Email, &person.OpenLoans)
	})
	if err != nil {
		return state, err
	}
	state.Loans, err = readRows(ctx, tx, `
		SELECT l.id, e.name, e.tag, m.name, to_char(l.checked_out_on, 'YYYY-MM-DD'),
		    to_char(l.due_on, 'YYYY-MM-DD'), COALESCE(to_char(l.returned_on, 'YYYY-MM-DD'), ''),
		    CASE WHEN l.returned_on IS NOT NULL THEN 'Returned'
		         WHEN l.due_on < CURRENT_DATE THEN 'Overdue'
		         ELSE 'On loan' END
		FROM loans AS l
		JOIN equipment AS e ON e.id = l.equipment_id
		JOIN members AS m ON m.id = l.member_id
		ORDER BY l.returned_on IS NOT NULL, l.due_on, l.id DESC`, func(rows *sql.Rows, record *loan) error {
		return rows.Scan(&record.ID, &record.Asset, &record.Tag, &record.Member,
			&record.CheckedOutOn, &record.DueOn, &record.ReturnedOn, &record.Status)
	})
	if err != nil {
		return state, err
	}
	return state, tx.Commit()
}

func readRows[T any](ctx context.Context, tx *sql.Tx, query string, scan func(*sql.Rows, *T) error) ([]T, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]T, 0)
	for rows.Next() {
		var item T
		if err := scan(rows, &item); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
