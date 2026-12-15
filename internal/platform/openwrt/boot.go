package openwrt

import (
	"context"
	"errors"
)

func CaptureBoot(ctx context.Context) (func(context.Context) error, error) {
	script := Init
	if fallbackService() {
		script = Fallback
	}
	native, err := Enabled(ctx, script)
	if err != nil {
		return nil, err
	}
	delayed, err := Enabled(ctx, BootInit)
	if err != nil {
		return nil, err
	}
	var value string
	if script == Init {
		value, err = get(ctx, "enabled")
		if err != nil {
			return nil, err
		}
	}
	return func(ctx context.Context) error {
		restore := func(name string, want bool) error {
			if got, err := Enabled(ctx, name); err == nil && got == want {
				return nil
			}
			action := "disable"
			if want {
				action = "enable"
			}
			err := do(ctx, name, action)
			got, verify := Enabled(ctx, name)
			if verify != nil || got != want {
				return errors.Join(err, verify, errors.New("failed to restore "+name))
			}
			return nil
		}
		result := errors.Join(restore(script, native), restore(BootInit, delayed))
		if script == Init {
			if got, err := get(ctx, "enabled"); err != nil || got != value {
				const key = "sing-box.main.enabled"
				if value == "" {
					err = do(ctx, "/sbin/uci", "delete", key)
				} else {
					err = do(ctx, "/sbin/uci", "set", key+"="+value)
				}
				if err == nil {
					err = do(ctx, "/sbin/uci", "commit", "sing-box")
				}
				got, verify := get(ctx, "enabled")
				if err != nil || verify != nil || got != value {
					return errors.Join(result, err, verify, errors.New("failed to restore sing-box UCI startup"))
				}
			}
		}
		return result
	}, nil
}
