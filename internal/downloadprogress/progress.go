package downloadprogress

import (
	"io"
	"time"
)

// New reports increasing download percentages at most once per interval, plus
// the final download percentage. Callers signal installation after verification.
func New(size int64, interval time.Duration, report func(int)) io.Writer {
	return &writer{size: size, interval: interval, report: report}
}

type writer struct {
	size, written int64
	interval      time.Duration
	lastReport    time.Time
	lastPercent   int
	report        func(int)
}

func (p *writer) Write(data []byte) (int, error) {
	if p.size > 0 {
		p.written = min(p.size, p.written+int64(len(data)))
		percent := min(99, int(100*p.written/p.size))
		if percent <= p.lastPercent {
			return len(data), nil
		}
		now := time.Now()
		if percent == 99 || now.Sub(p.lastReport) >= p.interval {
			p.lastPercent, p.lastReport = percent, now
			p.report(percent)
		}
	}
	return len(data), nil
}
