package platform

import (
	"context"
	"errors"

	"github.com/Leovikii/sing-man/internal/platform/openwrt"
)

// Capture both flags independently. A machine may already have both enabled.
func CaptureBoot(ctx context.Context) (func(context.Context) error, error) {
	if !Debian() {
		return openwrt.CaptureBoot(ctx)
	}
	service := debianCoreService(ctx)
	native, err := debianEnabled(ctx, service+".service")
	if err != nil {
		return nil, err
	}
	delayed, err := CoreBootDelayed(ctx)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		restore := func(name string, want bool) error {
			read := func() (bool, error) { return debianEnabled(ctx, name+".service") }
			if got, err := read(); err == nil && got == want {
				return nil
			}
			action := "disable"
			if want {
				action = "enable"
			}
			err := Service(ctx, name, action)
			got, verify := read()
			if verify != nil || got != want {
				return errors.Join(err, verify, errors.New("failed to restore "+name))
			}
			return nil
		}
		return errors.Join(restore(service, native), restore("sing-man-core-boot", delayed))
	}, nil
}
