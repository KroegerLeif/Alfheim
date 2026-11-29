package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"alfheim/dashboard/internal/features/apphealth"
	"alfheim/dashboard/internal/features/integrations/homeassistant"
	"alfheim/dashboard/internal/features/integrations/media"
	"alfheim/dashboard/internal/features/kiosk"
)

// kioskConfig is what the kiosk summary needs besides the plugin stack.
type kioskConfig struct {
	choresURL     string
	choresEnabled bool
	householdURL  string
	http          *http.Client
}

// newKioskHandler wires the kiosk summary (#964). Each source reads through
// the feature that owns the data; chores is left out when the app is not
// installed, so it is never called.
func newKioskHandler(s *integrationStack, health apphealth.Service, log *slog.Logger) *kiosk.Handler {
	src := kiosk.Sources{
		Members: kiosk.HouseholdClient{BaseURL: s.kiosk.householdURL, HTTP: s.kiosk.http},
		Home:    homeSource{snap: s.ha.Member},
		Media:   mediaSource{svc: s.media},
		Health:  healthSource{svc: health},
	}
	if s.kiosk.choresEnabled {
		src.Chores = kiosk.ChoresClient{BaseURL: s.kiosk.choresURL, HTTP: s.kiosk.http}
	}
	return kiosk.NewHandler(kiosk.NewService(src, kiosk.DefaultTimeout, log), log)
}

// homeSnapshot is the Home Assistant read the kiosk needs.
type homeSnapshot interface {
	Snapshot(ctx context.Context, householdID uuid.UUID) (homeassistant.StatusResponse, []homeassistant.EntityState, error)
}

type homeSource struct{ snap homeSnapshot }

// Home implements kiosk.HomeSource; a disabled plugin is never asked for states.
func (h homeSource) Home(ctx context.Context, c kiosk.Caller) (kiosk.Home, error) {
	status, states, err := h.snap.Snapshot(ctx, c.HouseholdID)
	if err != nil {
		return kiosk.Home{}, err
	}
	if !status.Enabled {
		return kiosk.Home{}, kiosk.ErrDisabled
	}
	out := kiosk.Home{AllowControl: status.AllowControl, Entities: make([]kiosk.Entity, 0, len(states))}
	for _, e := range states {
		out.Entities = append(out.Entities, kiosk.Entity{
			EntityID: e.EntityID, Name: e.FriendlyName, State: e.State, Unit: e.Unit, Found: e.Found,
		})
	}
	return out, nil
}

// nowPlaying is the media read the kiosk needs.
type nowPlaying interface {
	NowPlaying(ctx context.Context, householdID uuid.UUID) (media.NowPlaying, error)
}

type mediaSource struct{ svc nowPlaying }

// NowPlaying implements kiosk.MediaSource. No enabled media server means the
// section is disabled; servers that all failed make it unavailable.
func (m mediaSource) NowPlaying(ctx context.Context, c kiosk.Caller) ([]kiosk.Playing, error) {
	body, err := m.svc.NowPlaying(ctx, c.HouseholdID)
	if err != nil {
		return nil, err
	}
	if len(body.Sources) == 0 {
		return nil, kiosk.ErrDisabled
	}
	healthy := false
	for _, src := range body.Sources {
		healthy = healthy || src.Status == "ok"
	}
	if !healthy {
		return nil, errAllMediaSourcesFailed
	}
	out := make([]kiosk.Playing, 0, len(body.Items))
	for _, it := range body.Items {
		out = append(out, kiosk.Playing{
			Source: it.Source, SessionID: it.SessionID, Title: it.Title, Artist: it.Artist,
			Device: it.Device, State: string(it.State), CanControl: it.CanControl,
		})
	}
	return out, nil
}

type healthSource struct{ svc apphealth.Service }

// Health implements kiosk.HealthSource from the cached probe snapshot.
func (h healthSource) Health(ctx context.Context) (kiosk.Health, error) {
	snap := h.svc.Snapshot(ctx)
	apps := make(map[string]string, len(snap.Apps))
	for id, state := range snap.Apps {
		apps[id] = string(state)
	}
	return kiosk.Health{Apps: apps, CheckedAt: snap.CheckedAt}, nil
}

// errAllMediaSourcesFailed marks the media section unavailable when every
// enabled server failed to answer.
var errAllMediaSourcesFailed = errors.New("kiosk: every enabled media server failed")
