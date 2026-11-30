package kiosk

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
)

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// fakeSource answers every source interface. It records the household it was
// asked for, so tests can prove the caller's household is all it sees.
type fakeSource struct {
	err   error
	delay time.Duration
	seen  chan uuid.UUID
}

func (f fakeSource) wait(ctx context.Context, c Caller) error {
	if f.seen != nil {
		f.seen <- c.HouseholdID
	}
	select {
	case <-time.After(f.delay):
		return f.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f fakeSource) Members(ctx context.Context, c Caller) ([]Member, error) {
	return []Member{{UserID: "u1", Name: "Ann"}}, f.wait(ctx, c)
}

func (f fakeSource) Today(ctx context.Context, c Caller) (ChoresToday, error) {
	return ChoresToday{Total: 2, Items: []Chore{{ID: "i1", Title: "Dishes"}}}, f.wait(ctx, c)
}

func (f fakeSource) Home(ctx context.Context, c Caller) (Home, error) {
	return Home{Entities: []Entity{{EntityID: "light.kitchen"}}}, f.wait(ctx, c)
}

func (f fakeSource) NowPlaying(ctx context.Context, c Caller) ([]Playing, error) {
	return []Playing{{Title: "Song"}}, f.wait(ctx, c)
}

func (f fakeSource) Health(ctx context.Context) (Health, error) {
	return Health{Apps: map[string]string{"chores": "online"}}, f.wait(ctx, Caller{})
}

func allSources(f fakeSource) Sources {
	return Sources{Members: f, Chores: f, Home: f, Media: f, Health: f}
}

func TestSummary_AllSourcesOK(t *testing.T) {
	got := NewService(allSources(fakeSource{}), time.Second, discard()).Summary(context.Background(), Caller{})
	if got.Members.Status != StatusOK || got.Chores.Status != StatusOK || got.Home.Status != StatusOK ||
		got.Media.Status != StatusOK || got.Health.Status != StatusOK {
		t.Fatalf("statuses = %+v", got)
	}
	if got.Chores.Today.Items[0].Title != "Dishes" || got.Home.Home.Entities[0].EntityID != "light.kitchen" ||
		got.Media.Items[0].Title != "Song" || got.Members.Items[0].Name != "Ann" || got.Health.Health.Apps["chores"] != "online" {
		t.Fatalf("data = %+v", got)
	}
}

func TestSummary_SlowSourceTimesOutAlone(t *testing.T) {
	src := allSources(fakeSource{})
	src.Home = fakeSource{delay: time.Second}
	start := time.Now()
	got := NewService(src, 50*time.Millisecond, discard()).Summary(context.Background(), Caller{})
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("summary took %s; a slow source must not hold it up", elapsed)
	}
	if got.Home.Status != StatusUnavailable || got.Home.Home != nil {
		t.Fatalf("home = %+v, want unavailable without data", got.Home)
	}
	if got.Chores.Status != StatusOK || got.Members.Status != StatusOK {
		t.Fatalf("other sections must still answer: %+v", got)
	}
}

func TestSummary_StatesFromSourceErrors(t *testing.T) {
	src := Sources{
		Members: fakeSource{err: errors.New("household down")},
		Home:    fakeSource{err: ErrDisabled},
		Media:   fakeSource{err: ErrNotInstalled},
		Health:  fakeSource{},
	}
	got := NewService(src, time.Second, discard()).Summary(context.Background(), Caller{})
	if got.Members.Status != StatusUnavailable || len(got.Members.Items) != 0 || got.Members.Items == nil {
		t.Errorf("members = %+v, want unavailable with an empty list", got.Members)
	}
	if got.Chores.Status != StatusNotInstalled || got.Chores.Today != nil {
		t.Errorf("chores = %+v, want not_installed (nil source)", got.Chores)
	}
	if got.Home.Status != StatusDisabled {
		t.Errorf("home = %+v, want disabled", got.Home)
	}
	if got.Media.Status != StatusNotInstalled || got.Media.Items == nil {
		t.Errorf("media = %+v, want not_installed with an empty list", got.Media)
	}
}

func TestSummary_SourcesSeeOnlyTheCallersHousehold(t *testing.T) {
	seen := make(chan uuid.UUID, 8)
	f := fakeSource{seen: seen}
	src := Sources{Members: f, Chores: f, Home: f, Media: f}
	caller := Caller{HouseholdID: uuid.New()}
	NewService(src, time.Second, discard()).Summary(context.Background(), caller)
	close(seen)
	n := 0
	for id := range seen {
		n++
		if id != caller.HouseholdID {
			t.Fatalf("a source was asked for household %s, want only %s", id, caller.HouseholdID)
		}
	}
	if n != 4 {
		t.Fatalf("%d household-scoped sources were called, want 4", n)
	}
}
