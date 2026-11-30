package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"alfheim/dashboard/internal/features/apphealth"
	"alfheim/dashboard/internal/features/integrations/homeassistant"
	"alfheim/dashboard/internal/features/integrations/media"
	"alfheim/dashboard/internal/features/kiosk"
)

type fakeSnapshot struct {
	status homeassistant.StatusResponse
	states []homeassistant.EntityState
	err    error
}

func (f fakeSnapshot) Snapshot(context.Context, uuid.UUID) (homeassistant.StatusResponse, []homeassistant.EntityState, error) {
	return f.status, f.states, f.err
}

func TestHomeSource(t *testing.T) {
	enabled := homeassistant.StatusResponse{Enabled: true, AllowControl: true}
	got, err := homeSource{snap: fakeSnapshot{status: enabled, states: []homeassistant.EntityState{
		{EntityID: "light.k", FriendlyName: "Kitchen", State: "on", Found: true},
	}}}.Home(context.Background(), kiosk.Caller{})
	if err != nil || !got.AllowControl || got.Entities[0].Name != "Kitchen" || !got.Entities[0].Found {
		t.Fatalf("home = %+v, err %v", got, err)
	}
	if _, err := (homeSource{snap: fakeSnapshot{}}).Home(context.Background(), kiosk.Caller{}); !errors.Is(err, kiosk.ErrDisabled) {
		t.Errorf("a disabled plugin must report ErrDisabled, got %v", err)
	}
	boom := errors.New("boom")
	if _, err := (homeSource{snap: fakeSnapshot{err: boom}}).Home(context.Background(), kiosk.Caller{}); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
}

type fakeNowPlaying struct {
	body media.NowPlaying
	err  error
}

func (f fakeNowPlaying) NowPlaying(context.Context, uuid.UUID) (media.NowPlaying, error) {
	return f.body, f.err
}

func TestMediaSource(t *testing.T) {
	ok := media.NowPlaying{
		Items:   []media.Status{{Source: "jellyfin", SessionID: "s1", Title: "Song", State: media.StatePlaying, CanControl: true}},
		Sources: []media.SourceState{{Source: "navidrome", Status: "unreachable"}, {Source: "jellyfin", Status: "ok"}},
	}
	got, err := mediaSource{svc: fakeNowPlaying{body: ok}}.NowPlaying(context.Background(), kiosk.Caller{})
	if err != nil || len(got) != 1 || got[0].State != "playing" || !got[0].CanControl {
		t.Fatalf("items = %+v, err %v", got, err)
	}
	for name, tc := range map[string]struct {
		src  fakeNowPlaying
		want error
	}{
		"no server enabled": {src: fakeNowPlaying{}, want: kiosk.ErrDisabled},
		"all servers fail": {src: fakeNowPlaying{body: media.NowPlaying{
			Sources: []media.SourceState{{Source: "jellyfin", Status: "auth_failed"}},
		}}, want: errAllMediaSourcesFailed},
		"service error": {src: fakeNowPlaying{err: context.Canceled}, want: context.Canceled},
	} {
		if _, err := (mediaSource{svc: tc.src}).NowPlaying(context.Background(), kiosk.Caller{}); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

type fakeHealth struct{}

func (fakeHealth) Snapshot(context.Context) apphealth.Snapshot {
	return apphealth.Snapshot{Apps: map[string]apphealth.State{"chores": apphealth.StateOnline}, CheckedAt: time.Unix(1, 0)}
}

func TestHealthSource(t *testing.T) {
	got, err := healthSource{svc: fakeHealth{}}.Health(context.Background())
	if err != nil || got.Apps["chores"] != "online" || !got.CheckedAt.Equal(time.Unix(1, 0)) {
		t.Fatalf("health = %+v, err %v", got, err)
	}
}

// TestNewKioskHandler_LeavesOutChoresWhenNotInstalled builds the real wiring
// and checks the summary route answers without a chores source.
func TestNewKioskHandler_LeavesOutChoresWhenNotInstalled(t *testing.T) {
	s := testPluginService(t)
	s.kiosk = kioskConfig{choresEnabled: false, householdURL: "http://127.0.0.1:1", http: &http.Client{Timeout: time.Second}}
	h := newKioskHandler(s, fakeHealth{}, discardLogger())
	if h == nil {
		t.Fatal("no handler")
	}
	s.kiosk.choresEnabled = true
	if newKioskHandler(s, fakeHealth{}, discardLogger()) == nil {
		t.Fatal("no handler with chores")
	}
	rec := httptest.NewRecorder()
	h.Get(rec, httptest.NewRequest(http.MethodGet, kiosk.Path, nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 without caller context", rec.Code)
	}
}
