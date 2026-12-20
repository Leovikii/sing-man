package manager

import (
	"context"
	"errors"
	"log"
	"os"
	"time"
)

func bootLock(ctx context.Context) (*os.File, error) {
	deadline := time.Now().Add(12 * time.Minute)
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		lock, err := Lock()
		if !errors.Is(err, errBusy) {
			return lock, err
		}
		if attempt >= 8 && (!time.Now().Before(deadline) ||
			readUpdate("app").State != "updating" && readUpdate("core").State != "updating") {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second << min(attempt, 2)):
		}
	}
}

func changeBoot(ctx context.Context, before State, enabled, delay bool,
	capture func(context.Context) (func(context.Context) error, error),
	apply func(context.Context, bool, bool) error, save func(State) error, read func() (State, error)) error {
	next := before
	next.Delayed = delay
	next.Boot = &enabled
	if before.needsConfiguration() {
		return save(next)
	}
	restore, err := capture(ctx)
	if err != nil {
		return err
	}
	err = apply(ctx, enabled, delay)
	changed := err == nil
	if changed {
		err = save(next)
	}
	if err == nil {
		return nil
	}
	log.Printf("set sing-box startup: %v", err)
	recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	rollback := restore(recovery)
	if changed {
		// Atomic renames can succeed even if the final directory sync failed.
		matches := func() bool {
			state, err := read()
			return err == nil && state.Delayed == before.Delayed && (state.Boot == before.Boot || state.Boot != nil && before.Boot != nil && *state.Boot == *before.Boot)
		}
		if !matches() {
			if writeErr := save(before); writeErr != nil {
				rollback = errors.Join(rollback, writeErr)
			}
			if !matches() {
				rollback = errors.Join(rollback, errors.New("startup settings mismatch"))
			}
		}
	}
	if rollback != nil {
		log.Printf("restore sing-box startup: %v", rollback)
		return errors.New("could not restore sing-box startup")
	}
	return errors.New("could not change sing-box startup")
}
