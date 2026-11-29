package kiosk

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// DefaultTimeout bounds each source, so a polling kiosk always gets an answer.
const DefaultTimeout = 1500 * time.Millisecond

// MembersSource lists the household's members.
type MembersSource interface {
	Members(ctx context.Context, c Caller) ([]Member, error)
}

// ChoresSource reads today's chores.
type ChoresSource interface {
	Today(ctx context.Context, c Caller) (ChoresToday, error)
}

// HomeSource reads the Home Assistant view.
type HomeSource interface {
	Home(ctx context.Context, c Caller) (Home, error)
}

// MediaSource lists the household's media sessions.
type MediaSource interface {
	NowPlaying(ctx context.Context, c Caller) ([]Playing, error)
}

// HealthSource reads the app health snapshot.
type HealthSource interface {
	Health(ctx context.Context) (Health, error)
}

// Sources are the injected section sources. A nil source means its app is
// not installed and is never called.
type Sources struct {
	Members MembersSource
	Chores  ChoresSource
	Home    HomeSource
	Media   MediaSource
	Health  HealthSource
}

// Service builds the summary.
type Service struct {
	src     Sources
	timeout time.Duration
	log     *slog.Logger
}

// NewService returns a summary service with the per-source timeout.
func NewService(src Sources, timeout time.Duration, log *slog.Logger) *Service {
	return &Service{src: src, timeout: timeout, log: log}
}

// Summary asks every installed source concurrently and returns the sections
// that answered in time; the others report why they are missing.
func (s *Service) Summary(ctx context.Context, c Caller) Summary {
	var out Summary
	var wg sync.WaitGroup
	wg.Go(func() {
		items, st := fetch(ctx, s, "members", s.src.Members != nil, func(ctx context.Context) ([]Member, error) {
			return s.src.Members.Members(ctx, c)
		})
		out.Members = MembersSection{Status: st, Items: orEmpty(items)}
	})
	wg.Go(func() {
		today, st := fetch(ctx, s, "chores", s.src.Chores != nil, func(ctx context.Context) (ChoresToday, error) {
			return s.src.Chores.Today(ctx, c)
		})
		out.Chores = ChoresSection{Status: st, Today: ifOK(st, today)}
	})
	wg.Go(func() {
		home, st := fetch(ctx, s, "home", s.src.Home != nil, func(ctx context.Context) (Home, error) {
			return s.src.Home.Home(ctx, c)
		})
		out.Home = HomeSection{Status: st, Home: ifOK(st, home)}
	})
	wg.Go(func() {
		items, st := fetch(ctx, s, "media", s.src.Media != nil, func(ctx context.Context) ([]Playing, error) {
			return s.src.Media.NowPlaying(ctx, c)
		})
		out.Media = MediaSection{Status: st, Items: orEmpty(items)}
	})
	wg.Go(func() {
		h, st := fetch(ctx, s, "health", s.src.Health != nil, func(ctx context.Context) (Health, error) {
			return s.src.Health.Health(ctx)
		})
		out.Health = HealthSection{Status: st, Health: ifOK(st, h)}
	})
	wg.Wait()
	return out
}

type result[T any] struct {
	value T
	err   error
}

// fetch runs fn with the per-source timeout. A source that overruns is
// abandoned: its goroutine finishes into a buffered channel nobody reads, so
// it never touches the summary.
func fetch[T any](ctx context.Context, s *Service, name string, installed bool, fn func(context.Context) (T, error)) (T, Status) {
	var zero T
	if !installed {
		return zero, StatusNotInstalled
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	done := make(chan result[T], 1)
	go func() {
		v, err := fn(ctx)
		done <- result[T]{v, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			return zero, s.status(name, r.err)
		}
		return r.value, StatusOK
	case <-ctx.Done():
		return zero, s.status(name, ctx.Err())
	}
}

func orEmpty[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func ifOK[T any](st Status, v T) *T {
	if st != StatusOK {
		return nil
	}
	return &v
}

func (s *Service) status(name string, err error) Status {
	switch {
	case errors.Is(err, ErrDisabled):
		return StatusDisabled
	case errors.Is(err, ErrNotInstalled):
		return StatusNotInstalled
	default:
		s.log.Warn("kiosk source unavailable", slog.String("source", name), slog.String("error", err.Error()))
		return StatusUnavailable
	}
}
