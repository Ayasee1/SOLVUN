package retention

import (
	"errors"
	"testing"
	"time"
)

type fakeEvents struct {
	cutoff time.Time
	rows   int64
	err    error
}

func (f *fakeEvents) PurgeBefore(cutoff time.Time) (int64, error) {
	f.cutoff = cutoff
	return f.rows, f.err
}

type fakeExposures struct {
	cutoff time.Time
	rows   int64
	err    error
}

func (f *fakeExposures) PurgeExposuresBefore(cutoff time.Time) (int64, error) {
	f.cutoff = cutoff
	return f.rows, f.err
}

func TestPurgeUsesWindow(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	events := &fakeEvents{rows: 12}
	exposures := &fakeExposures{rows: 3}

	removedEvents, removedExposures, err := Purge(now, 180*24*time.Hour, events, exposures)
	if err != nil {
		t.Fatal(err)
	}
	if removedEvents != 12 || removedExposures != 3 {
		t.Errorf("removed = %d/%d, want 12/3", removedEvents, removedExposures)
	}
	want := now.Add(-180 * 24 * time.Hour)
	if !events.cutoff.Equal(want) || !exposures.cutoff.Equal(want) {
		t.Errorf("cutoff = %s/%s, want %s", events.cutoff, exposures.cutoff, want)
	}
}

func TestPurgeDisabledDoesNothing(t *testing.T) {
	events := &fakeEvents{rows: 12}
	exposures := &fakeExposures{rows: 3}

	if _, _, err := Purge(time.Now(), 0, events, exposures); err != nil {
		t.Fatal(err)
	}
	if !events.cutoff.IsZero() || !exposures.cutoff.IsZero() {
		t.Error("purge ran with a disabled window")
	}
}

func TestPurgeStopsOnFirstError(t *testing.T) {
	wantErr := errors.New("database down")
	events := &fakeEvents{err: wantErr}
	exposures := &fakeExposures{rows: 3}

	if _, _, err := Purge(time.Now(), time.Hour, events, exposures); !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want %v", err, wantErr)
	}
	if !exposures.cutoff.IsZero() {
		t.Error("exposures were purged after an events failure")
	}
}
