package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed schema.sql
var schemaSQL string

//go:embed demo.sql
var demoSQL string

//go:embed web/index.html web/style.css web/app.js
var assets embed.FS

type equipment struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Tag      string `json:"tag"`
	Status   string `json:"status"`
}

type member struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	OpenLoans int64  `json:"openLoans"`
}

type loan struct {
	ID           int64  `json:"id"`
	Asset        string `json:"asset"`
	Tag          string `json:"tag"`
	Member       string `json:"member"`
	CheckedOutOn string `json:"checkedOutOn"`
	DueOn        string `json:"dueOn"`
	ReturnedOn   string `json:"returnedOn"`
	Status       string `json:"status"`
}

type desk struct {
	Today     string      `json:"today"`
	Equipment []equipment `json:"equipment"`
	Members   []member    `json:"members"`
	Loans     []loan      `json:"loans"`
}

func (db *database) snapshot() (desk, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	state := desk{
		Equipment: make([]equipment, 0), Members: make([]member, 0), Loans: make([]loan, 0),
	}
	if err := db.script("BEGIN"); err != nil {
		return state, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = db.script("ROLLBACK")
		}
	}()

	clock, err := db.query("SELECT date('now', 'localtime')")
	if err != nil {
		return state, err
	}
	state.Today = clock[0][0].(string)

	items, err := db.query(`
        SELECT e.id, e.name, e.category, e.tag, CASE
            WHEN l.id IS NULL THEN 'Available'
            WHEN l.due_on < ? THEN 'Overdue'
            ELSE 'On loan' END
        FROM equipment AS e
        LEFT JOIN loans AS l ON l.equipment_id = e.id AND l.returned_on IS NULL
        ORDER BY e.name COLLATE NOCASE, e.id`, state.Today)
	if err != nil {
		return state, err
	}
	for _, row := range items {
		state.Equipment = append(state.Equipment, equipment{
			row[0].(int64), row[1].(string), row[2].(string), row[3].(string), row[4].(string),
		})
	}

	people, err := db.query(`
        SELECT m.id, m.name, m.email, COUNT(l.id)
        FROM members AS m
        LEFT JOIN loans AS l ON l.member_id = m.id AND l.returned_on IS NULL
        GROUP BY m.id
        ORDER BY m.name COLLATE NOCASE, m.id`)
	if err != nil {
		return state, err
	}
	for _, row := range people {
		state.Members = append(state.Members, member{row[0].(int64), row[1].(string), row[2].(string), row[3].(int64)})
	}

	records, err := db.query(`
        SELECT l.id, e.name, e.tag, m.name, l.checked_out_on, l.due_on,
            COALESCE(l.returned_on, ''),
            CASE WHEN l.returned_on IS NOT NULL THEN 'Returned'
                 WHEN l.due_on < ? THEN 'Overdue'
                 ELSE 'On loan' END
        FROM loans AS l
        JOIN equipment AS e ON e.id = l.equipment_id
        JOIN members AS m ON m.id = l.member_id
        ORDER BY l.returned_on IS NOT NULL, l.due_on, l.id DESC`, state.Today)
	if err != nil {
		return state, err
	}
	for _, row := range records {
		state.Loans = append(state.Loans, loan{
			row[0].(int64), row[1].(string), row[2].(string), row[3].(string),
			row[4].(string), row[5].(string), row[6].(string), row[7].(string),
		})
	}
	err = db.script("COMMIT")
	committed = err == nil
	return state, err
}

type form struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Tag         string `json:"tag"`
	Email       string `json:"email"`
	EquipmentID int64  `json:"equipmentId"`
	MemberID    int64  `json:"memberId"`
	DueOn       string `json:"dueOn"`
}

func readForm(w http.ResponseWriter, r *http.Request) (form, bool) {
	var values form
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Send the form as JSON.")
		return values, false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&values); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "Invalid form data.")
		return values, false
	}
	values.Name = strings.TrimSpace(values.Name)
	values.Category = strings.TrimSpace(values.Category)
	values.Tag = strings.TrimSpace(values.Tag)
	values.Email = strings.TrimSpace(values.Email)
	return values, true
}

func validText(value string, maxLength int) bool {
	return value != "" && utf8.RuneCountInString(value) <= maxLength &&
		!strings.ContainsAny(value, "\x00\r\n")
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (db *database) mutate(w http.ResponseWriter, sql string, missing, conflict string, args ...any) {
	db.mu.Lock()
	rows, err := db.query(sql, args...)
	db.mu.Unlock()
	if err != nil {
		var problem *sqliteError
		if errors.As(err, &problem) {
			switch problem.code {
			case 2067, 787, 1811: // UNIQUE, FOREIGN KEY, or SQLite's RESTRICT action.
				writeError(w, http.StatusConflict, conflict)
				return
			case 275: // CHECK
				writeError(w, http.StatusBadRequest, "The values violate a database constraint.")
				return
			}
		}
		log.Printf("database write: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not save your change.")
		return
	}
	if len(rows) == 0 {
		writeError(w, http.StatusNotFound, missing)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": rows[0][0].(int64)})
}

func assetArgs(values form) ([]any, bool) {
	return []any{values.Name, values.Category, values.Tag},
		validText(values.Name, 100) && validText(values.Category, 60) && validText(values.Tag, 32)
}

func memberArgs(values form) ([]any, bool) {
	address, err := mail.ParseAddress(values.Email)
	return []any{values.Name, values.Email}, validText(values.Name, 100) &&
		validText(values.Email, 254) && err == nil && address.Address == values.Email
}

func (db *database) resource(mux *http.ServeMux, path, insert, update, remove, duplicate string, argsFor func(form) ([]any, bool)) {
	save := func(w http.ResponseWriter, r *http.Request) {
		values, ok := readForm(w, r)
		if !ok {
			return
		}
		args, valid := argsFor(values)
		if !valid {
			writeError(w, http.StatusBadRequest, "Check the required fields and their lengths.")
			return
		}
		if r.Method == http.MethodPost {
			db.mutate(w, insert, "", duplicate, args...)
			return
		}
		if id, ok := pathID(w, r); ok {
			db.mutate(w, update, "This record no longer exists.", duplicate, append(args, id)...)
		}
	}
	mux.HandleFunc("POST "+path, save)
	mux.HandleFunc("PUT "+path+"/{id}", save)
	mux.HandleFunc("DELETE "+path+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := pathID(w, r); ok {
			db.mutate(w, remove, "This record no longer exists.", "Loan history references this record.", id)
		}
	})
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "Invalid record ID.")
		return 0, false
	}
	return id, true
}

func (db *database) routes() http.Handler {
	mux := http.NewServeMux()
	web, err := fs.Sub(assets, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServer(http.FS(web)))
	mux.HandleFunc("GET /api/desk", func(w http.ResponseWriter, _ *http.Request) {
		state, err := db.snapshot()
		if err != nil {
			log.Printf("database read: %v", err)
			writeError(w, http.StatusInternalServerError, "Could not load the lending desk.")
			return
		}
		writeJSON(w, http.StatusOK, state)
	})
	db.resource(mux, "/api/equipment",
		"INSERT INTO equipment (name, category, tag) VALUES (?, ?, ?) RETURNING id",
		"UPDATE equipment SET name = ?, category = ?, tag = ? WHERE id = ? RETURNING id",
		"DELETE FROM equipment WHERE id = ? RETURNING id",
		"That asset tag is already in use.", assetArgs)
	db.resource(mux, "/api/members",
		"INSERT INTO members (name, email) VALUES (?, ?) RETURNING id",
		"UPDATE members SET name = ?, email = ? WHERE id = ? RETURNING id",
		"DELETE FROM members WHERE id = ? RETURNING id",
		"That email is already in use.", memberArgs)

	mux.HandleFunc("POST /api/loans", func(w http.ResponseWriter, r *http.Request) {
		values, ok := readForm(w, r)
		if !ok {
			return
		}
		if _, err := time.Parse(time.DateOnly, values.DueOn); err != nil ||
			values.EquipmentID <= 0 || values.MemberID <= 0 {
			writeError(w, http.StatusBadRequest, "Select an asset, a member, and a valid due date.")
			return
		}
		if values.DueOn < time.Now().Format(time.DateOnly) {
			writeError(w, http.StatusBadRequest, "The due date must be today or later.")
			return
		}
		db.mutate(w, `
            INSERT INTO loans (equipment_id, member_id, due_on)
			VALUES (?, ?, ?) RETURNING id`, "",
			"The equipment is already checked out, or the asset or member was removed.",
			values.EquipmentID, values.MemberID, values.DueOn)
	})
	mux.HandleFunc("POST /api/loans/{id}/return", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := pathID(w, r); ok {
			db.mutate(w, `UPDATE loans SET returned_on = date('now', 'localtime')
                WHERE id = ? AND returned_on IS NULL RETURNING id`,
				"This open loan no longer exists.", "Could not return this asset.", id)
		}
	})
	return http.NewCrossOriginProtection().Handler(mux)
}

func main() {
	port := flag.Int("port", 8080, "local HTTP port (0 selects a free port)")
	path := flag.String("db", "lending.sqlite", "path to the SQLite database")
	demo := flag.Bool("demo", false, "seed sample records when initializing a new database")
	flag.Parse()

	if err := serve(*port, *path, *demo); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func serve(port int, path string, demo bool) error {
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer listener.Close()
	db, err := openDatabase(path, demo)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.close()

	addr := listener.Addr().String()
	localhost := net.JoinHostPort("localhost", strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
	routes := db.routes()
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != addr && r.Host != localhost {
				http.Error(w, "Invalid host", http.StatusBadRequest)
				return
			}
			w.Header().Set("X-Content-Type-Options", "nosniff")
			routes.ServeHTTP(w, r)
		}),
	}
	log.Printf("Lending Desk is ready at http://%s", addr)
	return server.Serve(listener)
}
