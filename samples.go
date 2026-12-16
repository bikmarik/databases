package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"strings"
)

//go:embed db/samples/*.sql
var sampleFiles embed.FS

var errDeskPopulated = errors.New("the lending desk already contains records")

// sampleRequest distinguishes the first load from a confirmed replacement.
type sampleRequest struct {
	Replace  bool   `json:"replace"`
	Previous string `json:"previous"`
}

// chooseSample picks a bundled script, excluding the previous selection when possible.
func chooseSample(previous string) (string, string, error) {
	entries, err := sampleFiles.ReadDir("db/samples")
	if err != nil {
		return "", "", err
	}
	var choices []string
	for _, entry := range entries {
		if strings.TrimSuffix(entry.Name(), ".sql") != previous || len(entries) == 1 {
			choices = append(choices, entry.Name())
		}
	}
	// Only embedded names can become paths, even if the client supplies an invalid name.
	name := choices[rand.IntN(len(choices))]
	script, err := sampleFiles.ReadFile("db/samples/" + name)
	return strings.TrimSuffix(name, ".sql"), string(script), err
}

// loadSample applies a trusted, bundled SQL script atomically and refuses unconfirmed replacements.
func (db *database) loadSample(ctx context.Context, script string, replace bool) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Serialize writers so two simultaneous first loads cannot overwrite each other.
	if _, err := tx.ExecContext(ctx, "LOCK TABLE equipment, members, loans IN EXCLUSIVE MODE"); err != nil {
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
	if _, err := tx.ExecContext(ctx, script); err != nil {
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
	name, script, err := chooseSample(values.Previous)
	if err == nil {
		err = db.loadSample(r.Context(), script, values.Replace)
	}
	if errors.Is(err, errDeskPopulated) {
		writeError(w, http.StatusConflict, "Confirm before replacing the current records.")
		return
	}
	if err != nil {
		log.Printf("generate dataset: %v", err)
		writeError(w, http.StatusInternalServerError, "Could not load a sample dataset.")
		return
	}
	writeJSON(w, http.StatusOK, name)
}
