package community

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/navidrome/navidrome/conf"
	"github.com/navidrome/navidrome/log"
	"github.com/navidrome/navidrome/model"
	"github.com/navidrome/navidrome/server/events"
	"github.com/navidrome/navidrome/utils/singleton"
)

// ErrAlertCheckRunning is returned when a release check is requested while
// another one (scheduled or manual) is still going.
var ErrAlertCheckRunning = errors.New("release check already running")

// manualCheckTimeout bounds a manual run, which is not tied to a request
const manualCheckTimeout = 2 * time.Hour

// AlertsEnabled reports whether release alerts are configured to run.
func AlertsEnabled() bool {
	return conf.Server.EnableReleaseAlerts &&
		(conf.Server.MusicBrainz.Enabled || conf.Server.MetalArchives.Enabled)
}

// AlertCheckStatus describes the current or last release check.
type AlertCheckStatus struct {
	Running        bool       `json:"running"`
	Manual         bool       `json:"manual"`
	LastStartedAt  *time.Time `json:"lastStartedAt,omitempty"`
	LastFinishedAt *time.Time `json:"lastFinishedAt,omitempty"`
	LastNewAlerts  int        `json:"lastNewAlerts"`
	LastError      string     `json:"lastError,omitempty"`
}

// AlertRunner owns the single AlertChecker and makes sure only one check runs
// at a time, whether started by the schedule or by the "check now" button.
type AlertRunner struct {
	checker *AlertChecker
	mu      sync.Mutex
	status  AlertCheckStatus
}

// GetAlertRunner returns the process-wide runner.
func GetAlertRunner(ds model.DataStore, broker events.Broker) *AlertRunner {
	return singleton.GetInstance(func() *AlertRunner {
		return &AlertRunner{checker: NewAlertChecker(ds, broker)}
	})
}

func (r *AlertRunner) Status() AlertCheckStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status
}

func (r *AlertRunner) begin(manual bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status.Running {
		return ErrAlertCheckRunning
	}
	now := time.Now()
	r.status.Running = true
	r.status.Manual = manual
	r.status.LastStartedAt = &now
	return nil
}

func (r *AlertRunner) end(count int, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	r.status.Running = false
	r.status.LastFinishedAt = &now
	r.status.LastNewAlerts = count
	r.status.LastError = ""
	if err != nil {
		r.status.LastError = err.Error()
	}
}

// RunScheduled runs a normal check and waits for it. If a manual check is
// already running, the scheduled one is skipped.
func (r *AlertRunner) RunScheduled(ctx context.Context) (int, error) {
	if err := r.begin(false); err != nil {
		return 0, err
	}
	count, err := r.checker.Check(ctx)
	r.end(count, err)
	return count, err
}

// StartManual starts a forced check in the background and returns at once.
// It returns ErrAlertCheckRunning if a check is already going.
func (r *AlertRunner) StartManual(ctx context.Context) error {
	if err := r.begin(true); err != nil {
		return err
	}
	// detached from the request so closing the page doesn't stop the check
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), manualCheckTimeout)
	go func() {
		defer cancel()
		start := time.Now()
		log.Info(ctx, "Manual release alerts check started")
		count, err := r.checker.CheckNow(ctx)
		r.end(count, err)
		if err != nil {
			log.Error(ctx, "Manual release alerts check failed", "elapsed", time.Since(start), err)
			return
		}
		log.Info(ctx, "Manual release alerts check complete", "newAlerts", count, "elapsed", time.Since(start))
	}()
	return nil
}
