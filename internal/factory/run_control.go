package factory

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type RunControl struct {
	Paused             bool `json:"paused"`
	Effects            int  `json:"effects"`
	ModelCalls         int  `json:"model_calls"`
	MaxEffects         int  `json:"max_effects"`
	MaxModelCalls      int  `json:"max_model_calls"`
	ExtractionCalls    int  `json:"extraction_calls"`
	MaxExtractionCalls int  `json:"max_extraction_calls"`
}

func runControl(ctx context.Context, tx pgx.Tx, run string) (RunControl, error) {
	c := RunControl{MaxEffects: 1000, MaxModelCalls: 10, MaxExtractionCalls: 100}
	_, err := get(ctx, tx, "run-control", run, &c)
	if err != nil {
		return c, err
	}
	if c.Paused {
		return c, errors.New("run paused by operator")
	}
	return c, nil
}
func (s Store) consumeRunBudget(ctx context.Context, run string, model bool) error {
	return s.reserve(ctx, run, model, 0)
}

// Keep enough logical calls for the remaining stages and one first change.
// The allocation check and the debit share the same run lock.
var errModelCapacity = errors.New("insufficient model budget for remaining stages")

func (s Store) reserveGeneration(ctx context.Context, order Order, remaining int) error {
	if order.Kind == "new_product" {
		remaining += 3
	}
	return s.reserve(ctx, order.RunID, true, remaining)
}
func (s Store) reserve(ctx context.Context, run string, model bool, remaining int) error {
	// Reserve before provider/effect I/O in a short independent transaction.
	// Reservations survive caller rollback and do not serialize live traffic
	// behind a long build or a slow service response.
	return s.Transaction(ctx, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, "run-control", run); err != nil {
			return err
		}
		c, err := runControl(ctx, tx, run)
		if err != nil {
			return err
		}
		if model {
			if c.ModelCalls+remaining >= c.MaxModelCalls {
				return errModelCapacity
			}
			c.ModelCalls++
		} else {
			if c.Effects >= c.MaxEffects {
				return errors.New("run effect budget exhausted")
			}
			c.Effects++
		}
		return put(ctx, tx, "run-control", run, c)
	})
}

// SetRunPaused is called by the authenticated local operator CLI, never by a
// generated product or by client/customer text.
func (s Store) SetRunPaused(ctx context.Context, run string, paused bool) error {
	if !safeID.MatchString(run) {
		return errInvalid
	}
	return s.Transaction(ctx, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, "run-control", run); err != nil {
			return err
		}
		c := RunControl{MaxEffects: 1000, MaxModelCalls: 10, MaxExtractionCalls: 100}
		if _, err := get(ctx, tx, "run-control", run, &c); err != nil {
			return err
		}
		c.Paused = paused
		return put(ctx, tx, "run-control", run, c)
	})
}

func (s Store) consumeExtractionBudget(ctx context.Context, run string) error {
	return s.Transaction(ctx, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, "run-control", run); err != nil {
			return err
		}
		c, err := runControl(ctx, tx, run)
		if err != nil {
			return err
		}
		if c.ExtractionCalls >= c.MaxExtractionCalls {
			return errors.New("run extraction budget exhausted")
		}
		c.ExtractionCalls++
		return put(ctx, tx, "run-control", run, c)
	})
}
