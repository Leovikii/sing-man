package downloadprogress

import (
	"slices"
	"testing"
	"time"
)

func TestWriterThrottlesAndReportsEndOfDownload(t *testing.T) {
	var reports []int
	p := New(100, 24*time.Hour, func(percent int) { reports = append(reports, percent) }).(*writer)
	for _, size := range []int{10, 10, 1} {
		if n, err := p.Write(make([]byte, size)); n != size || err != nil {
			t.Fatalf("write = %d, %v", n, err)
		}
	}
	if !slices.Equal(reports, []int{10}) {
		t.Fatalf("before interval: %v", reports)
	}
	p.lastReport = time.Now().Add(-48 * time.Hour)
	p.Write(make([]byte, 20))
	p.Write(make([]byte, 59))
	p.Write(make([]byte, 1))
	if !slices.Equal(reports, []int{10, 41, 99}) {
		t.Fatalf("reports = %v", reports)
	}
}
