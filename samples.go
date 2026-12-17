package main

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/lib/pq"
)

//go:embed db/generate.sql
var generateSQL string

var errDeskPopulated = errors.New("the lending desk already contains records")

var errDeskBusy = errors.New("other changes kept the lending desk locked")

// sampleLockWait bounds how long a replacement keeps retrying while other writers hold the tables.
var sampleLockWait = 5 * time.Second

// sampleRequest distinguishes the first load from a confirmed replacement.
type sampleRequest struct {
	Replace  bool   `json:"replace"`
	Previous string `json:"previous"`
}

// sampleTheme supplies a vocabulary for generating equipment and unique asset tags.
type sampleTheme struct {
	name     string
	category string
	items    []string
}

// sampleThemes returns the ten lending contexts available to the generator.
func sampleThemes() []sampleTheme {
	return []sampleTheme{
		{"photo-studio", "Photography", []string{"Camera", "Tripod", "Flash", "Softbox", "Reflector", "Zoom Lens"}},
		{"bike-coop", "Bicycle repair", []string{"Repair Stand", "Floor Pump", "Hex Key Set", "Torque Wrench", "Chain Tool", "Spoke Wrench"}},
		{"campus-events", "Events", []string{"Projector", "Screen", "Lectern", "Speaker", "Handheld Mic", "Mixer"}},
		{"field-lab", "Field research", []string{"Binoculars", "GPS Receiver", "Compass", "Rain Gauge", "Field Recorder", "Thermometer"}},
		{"library", "Study aids", []string{"E-reader", "Laptop", "Tablet", "Calculator", "Desk Lamp", "Headphones"}},
		{"maker-space", "Workshop", []string{"Caliper", "Clamp", "Multimeter", "Glue Gun", "Screwdriver Set", "Level"}},
		{"music-school", "Instruments", []string{"Guitar", "Violin", "Flute", "Keyboard", "Cello", "Clarinet"}},
		{"robotics-club", "Robotics", []string{"Motor Kit", "Sensor Pack", "Controller", "Chassis", "Servo Kit", "Breadboard"}},
		{"sports-club", "Sports", []string{"Tennis Racket", "Football", "Basketball", "Yoga Mat", "Skipping Rope", "Volleyball"}},
		{"theatre", "Stage production", []string{"Spotlight", "Headset", "Costume Rack", "Steamer", "Stage Monitor", "Prop Trunk"}},
	}
}

// chooseSample picks a random theme, excluding the previous selection in this tab.
func chooseSample(previous string) sampleTheme {
	themes := sampleThemes()
	for i, theme := range themes {
		if theme.name == previous {
			themes = append(themes[:i], themes[i+1:]...)
			break
		}
	}
	return themes[rand.IntN(len(themes))]
}

// generate inserts new inventory, borrowers, and loan history in the caller's transaction.
func (theme sampleTheme) generate(ctx context.Context, tx *sql.Tx) error {
	first := []string{"Alex", "Sam", "Mina", "Robin", "Jo", "Kai", "Leila", "Noah"}
	last := []string{"Patel", "Novak", "Ortiz", "Chen", "Kim", "Silva", "Park", "Cole"}
	// Sampling without replacement keeps generated email addresses distinct.
	people := make([]string, 3)
	firstOrder, lastOrder := rand.Perm(len(first)), rand.Perm(len(last))
	for i := range people {
		people[i] = first[firstOrder[i]] + " " + last[lastOrder[i]]
	}
	_, err := tx.ExecContext(ctx, generateSQL, pq.Array(theme.items), theme.category,
		strings.ToUpper(theme.name), pq.Array(people))
	return err
}

// loadSample generates a dataset atomically and refuses unconfirmed replacements. While other
// writers hold the tables it retries for up to sampleLockWait, then returns errDeskBusy.
func (db *database) loadSample(ctx context.Context, theme sampleTheme, replace bool) error {
	deadline := time.Now().Add(sampleLockWait)
	for {
		err := db.trySample(ctx, theme, replace)
		var problem *pq.Error
		if !errors.As(err, &problem) || problem.Code != "55P03" { // Not lock_not_available.
			return err
		}
		if time.Now().After(deadline) {
			return errDeskBusy
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// trySample makes one attempt at loadSample's transaction.
func (db *database) trySample(ctx context.Context, theme sampleTheme, replace bool) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Serialize writers so two simultaneous first loads cannot overwrite each other. The tables
	// are locked one at a time, and checkouts and deletes lock them in other orders, so waiting
	// here while holding one of them could deadlock. NOWAIT fails instead, and the rollback
	// releases whatever this attempt already held.
	if _, err := tx.ExecContext(ctx, "LOCK TABLE equipment, members, loans IN EXCLUSIVE MODE NOWAIT"); err != nil {
		return err
	}
	if replace {
		// Keep identities advancing so stale browser tabs cannot edit a new record by its old ID.
		if _, err := tx.ExecContext(ctx, "DELETE FROM loans; DELETE FROM equipment; DELETE FROM members"); err != nil {
			return err
		}
	} else {
		populated, err := deskHasRecords(ctx, tx)
		if err != nil {
			return err
		}
		if populated {
			return errDeskPopulated
		}
	}
	if err := theme.generate(ctx, tx); err != nil {
		return fmt.Errorf("load sample: %w", err)
	}
	return tx.Commit()
}

// generateDataset loads a random preset or returns a conflict if the user must confirm first.
func (db *database) generateDataset(w http.ResponseWriter, r *http.Request) {
	values, ok := readJSON[sampleRequest](w, r)
	if !ok {
		return
	}
	theme := chooseSample(values.Previous)
	err := db.loadSample(r.Context(), theme, values.Replace)
	if errors.Is(err, errDeskPopulated) {
		writeError(w, http.StatusConflict, "Confirm before replacing the current records.")
		return
	}
	if errors.Is(err, errDeskBusy) {
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusServiceUnavailable, "Other changes are being saved. Try again in a moment.")
		return
	}
	if err != nil {
		log.Printf("generate dataset: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not load a sample dataset.")
		return
	}
	writeJSON(w, http.StatusOK, theme.name)
}
