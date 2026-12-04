// Package retention deletes behaviour data that has outlived its reporting
// window. Orders are deliberately never touched: they are business records,
// while analytics_events and experiment_exposures are operational telemetry.
package retention

import (
	"context"
	"log"
	"time"
)

// EventPurger removes analytics events older than a cutoff.
type EventPurger interface {
	PurgeBefore(cutoff time.Time) (int64, error)
}

// ExposurePurger removes experiment exposures older than a cutoff.
type ExposurePurger interface {
	PurgeExposuresBefore(cutoff time.Time) (int64, error)
}

// Purge runs one retention pass and returns the number of removed rows.
func Purge(now time.Time, window time.Duration, events EventPurger, exposures ExposurePurger) (int64, int64, error) {
	if window <= 0 {
		return 0, 0, nil
	}
	cutoff := now.Add(-window)
	removedEvents, err := events.PurgeBefore(cutoff)
	if err != nil {
		return removedEvents, 0, err
	}
	removedExposures, err := exposures.PurgeExposuresBefore(cutoff)
	return removedEvents, removedExposures, err
}

// Run purges once at startup and then once per interval until ctx is done.
func Run(ctx context.Context, window, interval time.Duration, events EventPurger, exposures ExposurePurger) {
	if window <= 0 {
		log.Println("analytics retention disabled")
		return
	}
	if interval <= 0 {
		interval = 24 * time.Hour
	}
	pass := func() {
		removedEvents, removedExposures, err := Purge(time.Now(), window, events, exposures)
		if err != nil {
			log.Printf("analytics retention failed: %v", err)
			return
		}
		if removedEvents > 0 || removedExposures > 0 {
			log.Printf("analytics retention removed %d events and %d exposures older than %s",
				removedEvents, removedExposures, window)
		}
	}
	pass()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pass()
		}
	}
}
