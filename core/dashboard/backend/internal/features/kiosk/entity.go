// Package kiosk answers GET /api/v1/kiosk/summary (#964): one cheap request
// that tells a wall-mounted tablet what is going on at home. It fans out to
// injected sources (members, chores, Home Assistant, media, app health) with a
// per-source timeout and returns whatever arrived; one slow or failing source
// never fails the response.
package kiosk

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Status says how a section of the summary was filled.
type Status string

// Section states.
const (
	StatusOK           Status = "ok"
	StatusUnavailable  Status = "unavailable"
	StatusDisabled     Status = "disabled"
	StatusNotInstalled Status = "not_installed"
)

// Sources answer these errors to mark a section as switched off instead of failing.
var (
	ErrDisabled     = errors.New("kiosk: source is disabled for this household")
	ErrNotInstalled = errors.New("kiosk: source is not installed")
)

// Caller is who asks: the verified household from the membership check and
// the caller's own token, which sources forward to the public app routes.
type Caller struct {
	HouseholdID uuid.UUID
	Subject     string
	AccessToken string
}

// Member is one household member as the kiosk shows them.
type Member struct {
	UserID string `json:"user_id"`
	// AppUserID is the id other apps store for the member, e.g. chores'
	// assigned_to (core/household's DeriveAppUserID).
	AppUserID string `json:"app_user_id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	Role      string `json:"role"`
}

// Chore is one of today's chore instances.
type Chore struct {
	ID         string  `json:"id"`
	TemplateID string  `json:"template_id"`
	Title      string  `json:"title"`
	Status     string  `json:"status"`
	AssignedTo *string `json:"assigned_to"`
	Points     int     `json:"points"`
}

// ChoresToday is today's chore status of the household.
type ChoresToday struct {
	Completed     int     `json:"completed"`
	Pending       int     `json:"pending"`
	Total         int     `json:"total"`
	CurrentStreak int     `json:"current_streak"`
	Items         []Chore `json:"items"`
}

// Entity is one pinned Home Assistant entity.
type Entity struct {
	EntityID string `json:"entity_id"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Unit     string `json:"unit"`
	Found    bool   `json:"found"`
}

// Home is the household's Home Assistant view.
type Home struct {
	// AllowControl mirrors the plugin setting; clients offer toggles only then.
	AllowControl bool     `json:"allow_control"`
	Entities     []Entity `json:"entities"`
}

// Playing is one media session.
type Playing struct {
	Source     string `json:"source"`
	SessionID  string `json:"session_id"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Device     string `json:"device"`
	State      string `json:"state"`
	CanControl bool   `json:"can_control"`
}

// Health is the cached health of the app backends.
type Health struct {
	Apps      map[string]string `json:"apps"`
	CheckedAt time.Time         `json:"checked_at"`
}
