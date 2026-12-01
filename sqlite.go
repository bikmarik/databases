package main

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>

static int bind_text(sqlite3_stmt *stmt, int index, const char *value, int size) {
    return sqlite3_bind_text(stmt, index, value, size, SQLITE_TRANSIENT);
}
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"
)

type database struct {
	conn *C.sqlite3
	mu   sync.Mutex
}

type sqliteError struct {
	code    int
	message string
}

func (e *sqliteError) Error() string { return e.message }

func openDatabase(path string, demo bool) (*database, error) {
	filename := C.CString(path)
	defer C.free(unsafe.Pointer(filename))
	var conn *C.sqlite3
	result := C.sqlite3_open(filename, &conn)
	if conn == nil {
		return nil, fmt.Errorf("allocate SQLite connection: code %d", result)
	}
	db := &database{conn: conn}
	if result != C.SQLITE_OK {
		err := db.err()
		db.close()
		return nil, err
	}
	C.sqlite3_busy_timeout(conn, 5000)
	if err := db.script("PRAGMA foreign_keys = ON; BEGIN IMMEDIATE;"); err != nil {
		db.close()
		return nil, err
	}
	// The version guard makes initial seeding atomic across simultaneous starts.
	rows, err := db.query("PRAGMA user_version")
	if err == nil {
		switch rows[0][0] {
		case int64(0):
			err = db.script(schemaSQL)
			if err == nil && demo {
				err = db.script(demoSQL)
			}
			if err == nil {
				err = db.script("PRAGMA user_version = 1")
			}
		case int64(1):
		default:
			err = fmt.Errorf("unsupported SQLite schema version %v", rows[0][0])
		}
	}
	if err == nil {
		err = db.script("COMMIT")
	}
	if err != nil {
		db.close()
		return nil, err
	}
	return db, nil
}

func (db *database) close() { C.sqlite3_close(db.conn) }

func (db *database) err() error {
	return &sqliteError{int(C.sqlite3_extended_errcode(db.conn)), C.GoString(C.sqlite3_errmsg(db.conn))}
}

func (db *database) script(sql string) error {
	source := C.CString(sql)
	defer C.free(unsafe.Pointer(source))
	if C.sqlite3_exec(db.conn, source, nil, nil, nil) != C.SQLITE_OK {
		return db.err()
	}
	return nil
}

// Callers serialize access to the connection, including any surrounding transaction.
func (db *database) query(sql string, args ...any) ([][]any, error) {
	source := C.CString(sql)
	defer C.free(unsafe.Pointer(source))
	var stmt *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(db.conn, source, -1, &stmt, nil) != C.SQLITE_OK {
		return nil, db.err()
	}
	defer C.sqlite3_finalize(stmt)

	for i, arg := range args {
		var result C.int
		switch value := arg.(type) {
		case string:
			raw := C.CString(value)
			result = C.bind_text(stmt, C.int(i+1), raw, C.int(len(value)))
			C.free(unsafe.Pointer(raw))
		case int64:
			result = C.sqlite3_bind_int64(stmt, C.int(i+1), C.sqlite3_int64(value))
		default:
			return nil, fmt.Errorf("unsupported SQL argument %T", arg)
		}
		if result != C.SQLITE_OK {
			return nil, db.err()
		}
	}

	rows := make([][]any, 0)
	for {
		switch C.sqlite3_step(stmt) {
		case C.SQLITE_DONE:
			return rows, nil
		case C.SQLITE_ROW:
			row := make([]any, int(C.sqlite3_column_count(stmt)))
			for i := range row {
				col := C.int(i)
				switch C.sqlite3_column_type(stmt, col) {
				case C.SQLITE_INTEGER:
					row[i] = int64(C.sqlite3_column_int64(stmt, col))
				case C.SQLITE_TEXT:
					value := C.sqlite3_column_text(stmt, col)
					row[i] = C.GoStringN((*C.char)(unsafe.Pointer(value)), C.sqlite3_column_bytes(stmt, col))
				case C.SQLITE_NULL:
				default:
					return nil, fmt.Errorf("unexpected SQLite column type for column %d", i)
				}
			}
			rows = append(rows, row)
		default:
			return nil, db.err()
		}
	}
}
