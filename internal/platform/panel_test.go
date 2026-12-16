package platform

import (
	"context"
	"errors"
	"testing"
)

func TestPanelRestartWaitsForTerminatingWorker(t *testing.T) {
	probes := 0
	err := waitPanelStop(t.Context(), func(ctx context.Context, name string) (int, bool, error) {
		if name == workerUnit {
			probes++
			if probes == 1 {
				return 42, true, nil
			}
		}
		return 0, false, nil
	})
	if err != nil || probes != 2 {
		t.Fatal(probes, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := waitPanelStop(ctx, func(context.Context, string) (int, bool, error) { return 1, true, nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
