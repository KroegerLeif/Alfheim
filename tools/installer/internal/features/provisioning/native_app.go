package provisioning

import (
	"context"
	"fmt"
	"time"
)

// Native client (ADR 0011, point 5; #896).
const (
	// NativeAppName is the Zitadel application of the native apps.
	NativeAppName = "Alfheim Native"
	// NativeRedirectURI is the custom-scheme callback of the PKCE flow.
	// Claimed HTTPS links are not used: every instance has its own domain.
	NativeRedirectURI = "alfheim://oauth/callback"
	// NativeLogoutRedirectURI is where Zitadel returns after sign-out.
	NativeLogoutRedirectURI = "alfheim://oauth/logout"
	// NativeClientIDEnvKey holds the native client id in .env; clients
	// discover it from the instance, operators read it from the summary.
	NativeClientIDEnvKey = "ALFHEIM_NATIVE_CLIENT_ID"
)

// NativeAppSpec is the native client's application. devMode matches the web
// client so a plain-HTTP development stack can also sign a test client in.
func NativeAppSpec(devMode bool) AppSpec {
	return AppSpec{
		Name:                   NativeAppName,
		Type:                   AppTypeNative,
		RedirectURIs:           []string{NativeRedirectURI},
		PostLogoutRedirectURIs: []string{NativeLogoutRedirectURI},
		DevMode:                devMode,
	}
}

// TokenLifetimes are the instance-wide OIDC token lifetimes. Zitadel sets
// them per instance, not per application, so web and native clients share
// them.
type TokenLifetimes struct {
	AccessToken time.Duration
	IDToken     time.Duration
	// RefreshIdle ends a refresh token that was not used for this long.
	RefreshIdle time.Duration
	// RefreshAbsolute ends a refresh token this long after sign-in, used or not.
	RefreshAbsolute time.Duration
}

// DefaultTokenLifetimes keeps access tokens short and lets a wall-mounted
// tablet or a phone stay signed in while it is used at least monthly.
var DefaultTokenLifetimes = TokenLifetimes{
	AccessToken:     time.Hour,
	IDToken:         time.Hour,
	RefreshIdle:     30 * 24 * time.Hour,
	RefreshAbsolute: 90 * 24 * time.Hour,
}

// ensureNativeApp reconciles the native client; a spec without a name skips it.
func ensureNativeApp(ctx context.Context, c Client, projectID string, spec AppSpec, existing map[string]string) (string, error) {
	if spec.Name == "" {
		return "", nil
	}
	spec.Type = AppTypeNative
	spec.ExistingClientID = existing[NativeClientIDEnvKey]
	creds, err := c.EnsureOIDCApp(ctx, projectID, spec)
	if err != nil {
		return "", fmt.Errorf("provisioning: ensure app %q: %w", spec.Name, err)
	}
	return creds.ClientID, nil
}

// NativeAppWarning is the operator-facing message for a native client that
// could not be reconciled on an existing installation.
func NativeAppWarning(cause error) string {
	return fmt.Sprintf("WARNING: the native app client %q could not be set up in Zitadel: %v\n"+
		"  The web apps are not affected; the iPad, iOS and Android apps cannot sign in until it exists.\n"+
		"  Re-run alfheim-setup update to retry.", NativeAppName, cause)
}

// TokenLifetimesWarning is the operator-facing message for token lifetimes
// that could not be set on an existing installation.
func TokenLifetimesWarning(cause error) string {
	return fmt.Sprintf("WARNING: the Zitadel token lifetimes could not be set: %v\n"+
		"  Zitadel's own defaults stay in effect. Set them under Default settings -> OIDC token lifetimes,\n"+
		"  or re-run alfheim-setup update with a PAT that has IAM_OWNER rights.", cause)
}
