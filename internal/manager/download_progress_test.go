package manager

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeDownloadProgress(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "progress-core.json")
	job := updateState{ID: "current", State: "updating", Progress: 20}
	for _, test := range []struct {
		update updateState
		record progressRecord
		want   int
	}{
		{job, progressRecord{"previous", 88}, 20},
		{job, progressRecord{"current", 10}, 20},
		{job, progressRecord{"current", 64}, 64},
		{job, progressRecord{"current", 100}, 20},
		{updateState{ID: job.ID, State: "success"}, progressRecord{"current", 99}, 0},
		{updateState{ID: job.ID, State: "updating", Progress: 100}, progressRecord{"current", 99}, 100},
	} {
		if err := writeDownloadProgress(path, test.record); err != nil {
			t.Fatal(err)
		}
		if got := mergeDownloadProgress(path, test.update).Progress; got != test.want {
			t.Fatalf("progress for %+v with %+v = %d, want %d", test.update, test.record, got, test.want)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("progress directory has %d files, read error %v", len(entries), err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := mergeDownloadProgress(path, job).Progress; got != job.Progress {
		t.Fatalf("progress after removing runtime file = %d", got)
	}
}
