// Package alerttest holds a fake [alert.Recorder] for tests.
package alerttest

import (
	"context"
	"sync"

	"github.com/raf555/scraper/pkg/alert"
)

// Alert is one call to [Recorder.Record].
type Alert struct {
	Type        alert.Type
	Description string
}

// Recorder keeps every alert recorded on it. The zero value is ready to use, and it's safe for concurrent use.
type Recorder struct {
	mu     sync.Mutex
	alerts []Alert
}

var _ alert.Recorder = (*Recorder)(nil)

func (r *Recorder) Record(_ context.Context, typ alert.Type, description string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.alerts = append(r.alerts, Alert{
		Type:        typ,
		Description: description,
	})
}

// Alerts returns the alerts recorded so far, oldest first.
func (r *Recorder) Alerts() []Alert {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Alert(nil), r.alerts...)
}
