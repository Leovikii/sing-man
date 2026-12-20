package manager

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Leovikii/sing-man/internal/configuration"
)

func TestBootLockRecovery(t *testing.T) {
	isolatedMaintenance(t)
	synctest.Test(t, func(t *testing.T) {
		lock, err := Lock()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		if _, err := bootLock(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if _, err := bootLock(t.Context()); !errors.Is(err, errBusy) {
			t.Fatal(err)
		}
		time.AfterFunc(2*time.Second, func() { lock.Close() })
		acquired, err := bootLock(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		acquired.Close()
	})
}

func TestBootWaitsForUpdate(t *testing.T) {
	isolatedMaintenance(t)
	synctest.Test(t, func(t *testing.T) {
		lock, err := Lock()
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if err := setUpdate("core", updateState{State: "updating", QueuedAt: time.Now().Unix()}); err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(time.Minute, func() { lock.Close() })
		got, err := bootLock(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer got.Close()
		start := time.Now()
		if _, err := bootLock(t.Context()); !errors.Is(err, errBusy) || time.Since(start) < 12*time.Minute {
			t.Fatal("update lock did not time out", err)
		}
	})
}

func TestRollbackBootSettings(t *testing.T) {
	for _, step := range []string{"service", "save", "sync", "success"} {
		t.Run(step, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			native, helper := true, false
			disk := State{}
			failure := errors.New("injected")
			capture := func(context.Context) (func(context.Context) error, error) {
				return func(ctx context.Context) error { native, helper = true, false; return ctx.Err() }, nil
			}
			apply := func(context.Context, bool, bool) error {
				native = false
				if step == "service" {
					cancel()
					return failure
				}
				helper = true
				return nil
			}
			save := func(next State) error {
				if step == "save" {
					return failure
				}
				disk = next
				if step == "sync" && next.Delayed {
					return failure
				}
				return nil
			}
			err := changeBoot(ctx, disk, true, true, capture, apply, save, func() (State, error) { return disk, nil })
			if step == "success" {
				if err != nil || native || !helper || !disk.Delayed || disk.Boot == nil || !*disk.Boot {
					t.Fatal(err)
				}
			} else if err == nil || err.Error() != "could not change sing-box startup" || !native || helper || disk.Delayed || disk.Boot != nil {
				t.Fatalf("rollback: %v %+v", err, disk)
			}
		})
	}
}

func TestOverrideCache(t *testing.T) {
	c := &overrideCache{}
	for _, item := range []struct{ id, raw string }{{"a", "{}"}, {"a", "{}"}, {"b", "{}"}, {"b", "invalid"}, {"b", "{}"}} {
		raw := []byte(item.raw)
		p, l := c.available(item.id, configDigest(raw), raw)
		_, portErr := configuration.WithoutPortLimits(raw, false)
		_, logErr := configuration.ApplyLogLevel(raw, "info")
		wp, wl := portErr == nil, logErr == nil
		if p != wp || l != wl || c.profile != item.id || c.digest != configDigest(raw) {
			t.Fatal(item)
		}
	}
}

func TestRejectChangedRelease(t *testing.T) {
	isolatedMaintenance(t)
	for _, target := range []string{"app", "core"} {
		if err := setUpdate(target, updateState{State: "available", Accelerate: true, Version: "2.0.0"}); err != nil {
			t.Fatal(err)
		}
		err := (Manager{}).mutate(t.Context(), command{Kind: "installUpdate", Target: target, ExpectedVersion: "1.0.0"})
		if err == nil || readUpdate(target).State != "available" {
			t.Fatal(target, err)
		}
		if target == "core" {
			preview := true
			err = (Manager{}).mutate(t.Context(), command{Kind: "installUpdate", Target: target, ExpectedVersion: "2.0.0", CorePreview: &preview})
			if err == nil || readUpdate(target).State != "available" {
				t.Fatal("changed channel was accepted")
			}
		}
	}
}

func TestStartupBeforeConfiguration(t *testing.T) {
	state := State{ProfileRequired: true}
	for _, enabled := range []bool{true, false, true} {
		err := changeBoot(t.Context(), state, enabled, true, nil, nil, func(next State) error { state = next; return nil }, nil)
		if err != nil || state.Boot == nil || *state.Boot != enabled || !state.Delayed {
			t.Fatal(state, err)
		}
	}
}
