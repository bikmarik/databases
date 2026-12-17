package main

import (
	"context"
	"database/sql"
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

	"github.com/lib/pq"
)

//go:embed web/index.html web/schema.html web/schema.svg web/desk.css web/desk.js web/samples.js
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

// Each write has its own form so that unknown-field checks reject fields from other forms.
type assetForm struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	Tag      string `json:"tag"`
}

type memberForm struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type loanForm struct {
	EquipmentID int64  `json:"equipmentId"`
	MemberID    int64  `json:"memberId"`
	DueOn       string `json:"dueOn"`
}

// readJSON decodes one bounded JSON request or sends an HTTP error.
func readJSON[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var values T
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

func (db *database) mutate(w http.ResponseWriter, r *http.Request, query, missing, conflict string, args ...any) {
	var id int64
	err := db.QueryRowContext(r.Context(), query, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, missing)
		return
	}
	if err != nil {
		var problem *pq.Error
		if errors.As(err, &problem) {
			switch problem.Code {
			case "23505", "23503", "23001": // Unique, foreign key, or restrict violation.
				writeError(w, http.StatusConflict, conflict)
				return
			case "23514": // Check violation.
				message := "The values violate a database constraint."
				if problem.Constraint == "loan_due_date" {
					message = "The due date must be today or later."
				}
				writeError(w, http.StatusBadRequest, message)
				return
			}
		}
		log.Printf("database write: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not save your change.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

// assetArgs trims and validates an equipment form.
func assetArgs(values assetForm) ([]any, bool) {
	name := strings.TrimSpace(values.Name)
	category := strings.TrimSpace(values.Category)
	tag := strings.TrimSpace(values.Tag)
	return []any{name, category, tag},
		validText(name, 100) && validText(category, 60) && validText(tag, 32)
}

// memberArgs trims and validates a member form.
func memberArgs(values memberForm) ([]any, bool) {
	name := strings.TrimSpace(values.Name)
	email := strings.TrimSpace(values.Email)
	address, err := mail.ParseAddress(email)
	return []any{name, email}, validText(name, 100) &&
		validText(email, 254) && err == nil && address.Address == email
}

// resource registers create, update and delete routes for one register.
func resource[F any](db *database, mux *http.ServeMux, path, insert, update, remove, duplicate string, argsFor func(F) ([]any, bool)) {
	save := func(w http.ResponseWriter, r *http.Request) {
		values, ok := readJSON[F](w, r)
		if !ok {
			return
		}
		args, valid := argsFor(values)
		if !valid {
			writeError(w, http.StatusBadRequest, "Check the required fields and their lengths.")
			return
		}
		if r.Method == http.MethodPost {
			db.mutate(w, r, insert, "", duplicate, args...)
			return
		}
		if id, ok := pathID(w, r); ok {
			db.mutate(w, r, update, "This record no longer exists.", duplicate, append(args, id)...)
		}
	}
	mux.HandleFunc("POST "+path, save)
	mux.HandleFunc("PUT "+path+"/{id}", save)
	mux.HandleFunc("DELETE "+path+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := pathID(w, r); ok {
			db.mutate(w, r, remove, "This record no longer exists.", "Loan history references this record.", id)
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

// sqlScript serves a bundled SQL script as plain text with GET and HEAD support.
func sqlScript(script string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(script))
	}
}

// routes serves the embedded GUI and SQL files alongside the lending API.
func (db *database) routes() http.Handler {
	mux := http.NewServeMux()
	web, err := fs.Sub(assets, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServer(http.FS(web)))
	mux.HandleFunc("GET /db/schema.sql", sqlScript(schemaSQL))
	mux.HandleFunc("GET /db/generate.sql", sqlScript(generateSQL))
	mux.HandleFunc("POST /api/dataset", db.generateDataset)
	mux.HandleFunc("GET /api/desk", func(w http.ResponseWriter, r *http.Request) {
		state, err := db.snapshot(r.Context())
		if err != nil {
			log.Printf("database read: %v", err)
			writeError(w, http.StatusInternalServerError, "Could not load the lending desk.")
			return
		}
		writeJSON(w, http.StatusOK, state)
	})
	resource(db, mux, "/api/equipment",
		"INSERT INTO equipment (name, category, tag) VALUES ($1, $2, $3) RETURNING id",
		"UPDATE equipment SET name = $1, category = $2, tag = $3 WHERE id = $4 RETURNING id",
		"DELETE FROM equipment WHERE id = $1 RETURNING id",
		"That asset tag is already in use.", assetArgs)
	resource(db, mux, "/api/members",
		"INSERT INTO members (name, email) VALUES ($1, $2) RETURNING id",
		"UPDATE members SET name = $1, email = $2 WHERE id = $3 RETURNING id",
		"DELETE FROM members WHERE id = $1 RETURNING id",
		"That email is already in use.", memberArgs)

	mux.HandleFunc("POST /api/loans", func(w http.ResponseWriter, r *http.Request) {
		values, ok := readJSON[loanForm](w, r)
		if !ok {
			return
		}
		if due, err := time.Parse(time.DateOnly, values.DueOn); err != nil || due.Year() == 0 ||
			values.EquipmentID <= 0 || values.MemberID <= 0 {
			writeError(w, http.StatusBadRequest, "Select an asset, a member, and a valid due date.")
			return
		}
		db.mutate(w, r, `
            INSERT INTO loans (equipment_id, member_id, due_on)
			VALUES ($1, $2, $3::text::date) RETURNING id`, "",
			"The equipment is already checked out, or the asset or member was removed.",
			values.EquipmentID, values.MemberID, values.DueOn)
	})
	mux.HandleFunc("POST /api/loans/{id}/return", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := pathID(w, r); ok {
			// After LENDING_TIMEZONE moves west, a recent checkout can be dated after today.
			db.mutate(w, r, `UPDATE loans SET returned_on = GREATEST(CURRENT_DATE, checked_out_on)
                WHERE id = $1 AND returned_on IS NULL RETURNING id`,
				"This open loan no longer exists.", "Could not return this asset.", id)
		}
	})
	return http.NewCrossOriginProtection().Handler(mux)
}

func main() {
	port := flag.Int("port", 8080, "local HTTP port (0 selects a free port)")
	demo := flag.Bool("demo", false, "seed sample records when initializing a new database")
	flag.Parse()

	if err := run(*port, *demo); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

// run initializes PostgreSQL and serves the local desk until the listener stops.
func run(port int, demo bool) error {
	dsn := os.Getenv("DATABASE_URL")
	if strings.TrimSpace(dsn) == "" {
		return errors.New("set DATABASE_URL to the Lending Desk PostgreSQL connection string")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	db, err := openDatabase(ctx, dsn, os.Getenv("LENDING_TIMEZONE"), demo)
	cancel()
	if err != nil {
		return fmt.Errorf("open PostgreSQL database: %w", err)
	}
	defer db.Close()

	return serve(port, db.routes())
}

// allowedHost accepts only loopback names for the bound port, which blocks DNS rebinding.
func allowedHost(host string, port int) bool {
	suffix := ":" + strconv.Itoa(port)
	if host == "127.0.0.1"+suffix || host == "localhost"+suffix {
		return true
	}
	// Browsers omit the default HTTP port from the Host header.
	return port == 80 && (host == "127.0.0.1" || host == "localhost")
}

// serve listens on loopback or the container interface and accepts only local host names.
func serve(port int, routes http.Handler) error {
	host := "127.0.0.1"
	if os.Getenv("LENDING_CONTAINER") == "1" {
		// Docker forwards the published loopback port to the container's network interface.
		host = "0.0.0.0"
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer listener.Close()

	boundPort := listener.Addr().(*net.TCPAddr).Port
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(boundPort))
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !allowedHost(r.Host, boundPort) {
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
