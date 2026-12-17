package factory

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type RunControl struct {
	Paused        bool `json:"paused"`
	Effects       int  `json:"effects"`
	ModelCalls    int  `json:"model_calls"`
	MaxEffects    int  `json:"max_effects"`
	MaxModelCalls int  `json:"max_model_calls"`
}

func runControl(ctx context.Context, tx pgx.Tx, run string) (RunControl, error) {
	if err := lock(ctx, tx, "run-control", run); err != nil {
		return RunControl{}, err
	}
	c := RunControl{MaxEffects: 1000, MaxModelCalls: 10}
	_, err := get(ctx, tx, "run-control", run, &c)
	if err != nil {
		return c, err
	}
	if c.Paused {
		return c, errors.New("run paused by operator")
	}
	return c, nil
}
func consumeRunBudget(ctx context.Context, tx pgx.Tx, run string, model bool) error {
	c, err := runControl(ctx, tx, run)
	if err != nil {
		return err
	}
	if model {
		if c.ModelCalls >= c.MaxModelCalls {
			return errors.New("run model-call budget exhausted")
		}
		c.ModelCalls++
	} else {
		if c.Effects >= c.MaxEffects {
			return errors.New("run effect budget exhausted")
		}
		c.Effects++
	}
	return put(ctx, tx, "run-control", run, c)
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
		c := RunControl{MaxEffects: 1000, MaxModelCalls: 10}
		if _, err := get(ctx, tx, "run-control", run, &c); err != nil {
			return err
		}
		c.Paused = paused
		return put(ctx, tx, "run-control", run, c)
	})
}
