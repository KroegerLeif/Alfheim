package kiosk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

// appUserID mirrors core/household's DeriveAppUserID: the subject itself when
// it is a UUID, else uuid5(NAMESPACE_DNS, subject).
func appUserID(sub string) string {
	if parsed, err := uuid.Parse(sub); err == nil {
		return parsed.String()
	}
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte(sub)).String()
}

// getJSON calls another app's public route as the caller: their bearer token
// and the verified household, never a service credential.
func getJSON(ctx context.Context, client *http.Client, url string, c Caller, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("kiosk: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	req.Header.Set("X-Household-ID", c.HouseholdID.String())
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("kiosk: GET %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("kiosk: GET %s answered %d", url, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("kiosk: decode %s: %w", url, err)
	}
	return nil
}

// ChoresClient reads today's chores from the chores app's public routes.
type ChoresClient struct {
	BaseURL string
	HTTP    *http.Client
}

type choresSummary struct {
	CurrentStreak       int `json:"current_streak"`
	TodayCompletedCount int `json:"today_completed_count"`
	TodayPendingCount   int `json:"today_pending_count"`
	TodayTotalCount     int `json:"today_total_count"`
	TodayChores         []struct {
		ID            string  `json:"id"`
		TemplateID    string  `json:"template_id"`
		Status        string  `json:"status"`
		AssignedTo    *string `json:"assigned_to"`
		PointsAwarded int     `json:"points_awarded"`
	} `json:"today_chores"`
}

type choreTemplate struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Points int    `json:"points"`
}

// Today implements ChoresSource: the summary and the templates (for titles)
// are read concurrently.
func (c ChoresClient) Today(ctx context.Context, caller Caller) (ChoresToday, error) {
	var (
		summary   choresSummary
		templates []choreTemplate
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return getJSON(gctx, c.HTTP, c.BaseURL+"/api/v1/chores/integrations/summary", caller, &summary)
	})
	g.Go(func() error {
		return getJSON(gctx, c.HTTP, c.BaseURL+"/api/v1/chores/templates?limit=200", caller, &templates)
	})
	if err := g.Wait(); err != nil {
		return ChoresToday{}, err
	}
	byID := make(map[string]choreTemplate, len(templates))
	for _, t := range templates {
		byID[t.ID] = t
	}
	out := ChoresToday{
		Completed: summary.TodayCompletedCount, Pending: summary.TodayPendingCount,
		Total: summary.TodayTotalCount, CurrentStreak: summary.CurrentStreak, Items: []Chore{},
	}
	for _, ch := range summary.TodayChores {
		t := byID[ch.TemplateID]
		points := ch.PointsAwarded
		if points == 0 {
			points = t.Points
		}
		out.Items = append(out.Items, Chore{
			ID: ch.ID, TemplateID: ch.TemplateID, Title: t.Name, Status: ch.Status,
			AssignedTo: ch.AssignedTo, Points: points,
		})
	}
	return out, nil
}

// HouseholdClient reads the members from core/household's public household
// detail route, which only answers members of that household.
type HouseholdClient struct {
	BaseURL string
	HTTP    *http.Client
}

type householdDetail struct {
	Members []struct {
		UserID    string `json:"user_id"`
		Email     string `json:"email"`
		Username  string `json:"username"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		AvatarURL string `json:"avatar_url"`
		Role      string `json:"role"`
	} `json:"members"`
}

// Members implements MembersSource.
func (h HouseholdClient) Members(ctx context.Context, caller Caller) ([]Member, error) {
	var detail householdDetail
	if err := getJSON(ctx, h.HTTP, h.BaseURL+"/api/v1/households/"+caller.HouseholdID.String(), caller, &detail); err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(detail.Members))
	for _, m := range detail.Members {
		name := strings.TrimSpace(m.FirstName + " " + m.LastName)
		for _, fallback := range []string{m.Username, m.Email} {
			if name == "" {
				name = fallback
			}
		}
		out = append(out, Member{
			UserID: m.UserID, AppUserID: appUserID(m.UserID), Name: name, AvatarURL: m.AvatarURL, Role: m.Role,
		})
	}
	return out, nil
}
