package provisioning

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// oidcSettingsPath is the Admin API resource of the instance token lifetimes;
// Zitadel 4 has no v2 write API for it.
const oidcSettingsPath = "/admin/v1/settings/oidc"

// EnsureTokenLifetimes implements Client. It reads the settings first and
// writes only when they differ, so a second run changes nothing.
func (c *HTTPClient) EnsureTokenLifetimes(ctx context.Context, want TokenLifetimes) error {
	raw, err := c.request(ctx, http.MethodGet, oidcSettingsPath, nil, "")
	if err != nil {
		return err
	}
	// Settings also carries a "details" object (sequence, change date), so
	// the values are decoded loosely and only the duration strings compared.
	var current struct {
		Settings map[string]any `json:"settings"`
	}
	if err := json.Unmarshal(raw, &current); err != nil {
		return fmt.Errorf("provisioning: decode oidc settings: %w", err)
	}
	body := map[string]string{
		"accessTokenLifetime":        seconds(want.AccessToken),
		"idTokenLifetime":            seconds(want.IDToken),
		"refreshTokenIdleExpiration": seconds(want.RefreshIdle),
		"refreshTokenExpiration":     seconds(want.RefreshAbsolute),
	}
	same := true
	for key, value := range body {
		if current.Settings[key] != value {
			same = false
		}
	}
	if same {
		return nil
	}
	if _, err := c.request(ctx, http.MethodPut, oidcSettingsPath, body, ""); err != nil {
		return fmt.Errorf("provisioning: update oidc settings: %w", err)
	}
	return nil
}

// seconds renders a duration the way Zitadel's JSON API does ("3600s").
func seconds(d time.Duration) string {
	return strconv.FormatInt(int64(d/time.Second), 10) + "s"
}
