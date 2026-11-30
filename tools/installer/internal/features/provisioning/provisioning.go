// Package provisioning reconciles the Zitadel project and OIDC applications
// that the Alfheim stack needs, so a fresh install can log in without a
// manual step in the Zitadel console.
//
// It is the Go replacement for scripts/zitadel-bootstrap.sh: the same
// reconciliation idea (search by name, create if missing, tolerate a
// no-changes response on update, reuse a known-good secret) but implemented
// against the Management API through an injectable Client, so it is
// unit-testable and shared between alfheim-setup and scripts/up.sh.
package provisioning

import (
	"context"
	"fmt"
	"strings"
)

// AppType selects how an OIDC application authenticates.
type AppType int

const (
	// AppTypePublicPKCE is a public, redirect-based SPA client: appType
	// USER_AGENT, authMethodType NONE, PKCE. Used for the one client shared
	// by every frontend.
	AppTypePublicPKCE AppType = iota
	// AppTypeConfidentialWeb is a server-side confidential client with a
	// client secret: appType WEB, authMethodType BASIC. Used for Grafana.
	AppTypeConfidentialWeb
	// AppTypeNative is a public client for installed apps (ADR 0011, #896):
	// appType NATIVE, authMethodType NONE, PKCE through the system browser
	// and a custom-scheme redirect URI.
	AppTypeNative
)

// AppSpec declares the OIDC application Provision should reconcile.
type AppSpec struct {
	// Name is the application's display name in Zitadel and the key used to
	// look it up idempotently.
	Name                   string
	Type                   AppType
	RedirectURIs           []string
	PostLogoutRedirectURIs []string
	// DevMode relaxes Zitadel's redirect URI validation (plain HTTP,
	// non-loopback hosts). It must be true whenever the installation is not
	// served over TLS.
	DevMode bool
	// ExistingClientID/-Secret are the credentials the caller already has on
	// file (from a previous run's .env), used to decide whether a secret
	// must be regenerated.
	ExistingClientID     string
	ExistingClientSecret string
}

// Credentials is what Zitadel hands back for a reconciled application.
// Secret is empty for a public client, which has none.
type Credentials struct {
	ClientID     string
	ClientSecret string
}

// Client is the subset of the Zitadel Management API Provision needs. It
// exists so the HTTP implementation can be swapped for a fake in tests.
type Client interface {
	// EnsureProject returns the id of a project named name, creating it if
	// it does not already exist.
	EnsureProject(ctx context.Context, name string) (id string, err error)
	// EnsureOIDCApp reconciles one OIDC application inside projectID and
	// returns its current credentials.
	EnsureOIDCApp(ctx context.Context, projectID string, spec AppSpec) (Credentials, error)
	// EnsureRegistrationDisabled turns self-registration off on the login
	// policy that applies to the installation's users and verifies it took
	// effect. Alfheim accounts are created by the operator (and invited
	// household members), never by a stranger reaching the login page.
	EnsureRegistrationDisabled(ctx context.Context) error
	// EnsureRoleAssertion makes Zitadel add the user's project roles to the
	// tokens issued for applications of projectID, which Grafana's role
	// mapping reads.
	EnsureRoleAssertion(ctx context.Context, projectID string) error
	// EnsureProjectRole creates role on projectID if it does not exist yet.
	EnsureProjectRole(ctx context.Context, projectID string, role RoleSpec) error
	// GrantProjectRole gives the organisation user with the given user name
	// the role roleKey on projectID, keeping any role the user already holds
	// there.
	GrantProjectRole(ctx context.Context, projectID, userName, roleKey string) error
	// EnsureIDP reconciles one social login provider on the instance and its
	// login policy (see ADR 0008). A disabled spec takes an existing provider
	// off the login page.
	EnsureIDP(ctx context.Context, spec IDPSpec) (IDPOutcome, error)
	// EnsureSMTP reconciles the installer's SMTP e-mail provider and the
	// login page's password reset link with it. A disabled spec removes the
	// provider and hides the link unless another provider is active.
	EnsureSMTP(ctx context.Context, spec SMTPSpec) (SMTPOutcome, error)
	// EnsureMachineUser reconciles a machine user with client credentials
	// (JWT access tokens) and returns its id and credentials.
	EnsureMachineUser(ctx context.Context, spec MachineUserSpec) (MachineCredentials, error)
	// EnsureTokenLifetimes sets the instance's token and refresh token
	// lifetimes, so they never depend on Zitadel's defaults.
	EnsureTokenLifetimes(ctx context.Context, want TokenLifetimes) error
}

// OperatorRoleKey is the Zitadel project role compose.prod.yaml's Grafana
// role mapping turns into the Grafana Admin role.
const OperatorRoleKey = "alfheim_operator"

// RoleSpec declares one project role.
type RoleSpec struct {
	Key         string
	DisplayName string
	Group       string
}

// OperatorRole is the role that grants access to Grafana.
var OperatorRole = RoleSpec{Key: OperatorRoleKey, DisplayName: "Alfheim operator", Group: "operations"}

// Input is everything Provision needs to compute the desired state. It is
// pure data so orchestrator/run.go and scripts/up.sh's `provision` subcommand
// can build it identically.
type Input struct {
	ProjectName string

	// WebApp is the one public PKCE client shared by the dashboard and every
	// app frontend.
	WebApp AppSpec
	// GrafanaApp is the confidential client used for Grafana's generic OAuth
	// integration.
	GrafanaApp AppSpec
	// NativeApp is the public client of the native iPadOS, iOS and Android
	// apps (#896). A spec without a name skips it.
	NativeApp AppSpec
	// Tokens are the instance token lifetimes; a zero value skips them.
	Tokens TokenLifetimes
	// Telemetry reports whether the optional observability stack runs
	// (OTEL_ENABLED). Without it Grafana is not deployed, so its client is
	// neither created nor touched; a later run with Telemetry set creates it.
	Telemetry bool
	// OperatorUserName is the Zitadel user name of the installation's initial
	// administrator, who is granted OperatorRole. Empty skips the grant (the
	// role itself is still created).
	OperatorUserName string
	// AuthOrigin is the public auth origin (OIDC issuer), for example
	// https://auth.example.com, used to build the providers' redirect URIs.
	AuthOrigin string
	// IDPs are the social login providers to reconcile. Each kind should be
	// listed even when disabled, so a provider the operator switched off is
	// taken off the login page.
	IDPs []IDPSpec
	// SMTP is the e-mail provider to reconcile; a zero spec means e-mail is
	// off.
	SMTP SMTPSpec
	// IntegrationsUser is the machine user the dashboard acts as for plugin
	// actions (#958). A zero spec skips it.
	IntegrationsUser MachineUserSpec
}

// Result carries the ids Provision resolved, in the shape orchestrator/run.go
// writes back into .env.
type Result struct {
	ProjectID   string
	WebClientID string
	// NativeClientID is the native app's client id; empty when it could not
	// be reconciled on an existing installation.
	NativeClientID string
	// GrafanaClientID and GrafanaSecret are empty when Input.Telemetry is
	// false; callers then keep whatever .env already holds.
	GrafanaClientID string
	GrafanaSecret   string
	// Warnings are non-fatal findings the operator must still see, such as
	// self-registration that could not be switched off on an existing
	// installation.
	Warnings []string
	// IDPs are the reconciled social login providers, in Input order. Empty
	// when they could not be reconciled on an existing installation.
	IDPs []IDPOutcome
	// SMTP is the reconciled e-mail configuration, nil when it could not be
	// reconciled on an existing installation.
	SMTP *SMTPOutcome
	// Integrations are the credentials of the integrations machine user;
	// empty when it could not be reconciled on an existing installation.
	Integrations MachineCredentials
}

// knownPlaceholderSecrets are values that must never be treated as a real,
// reusable secret. GRAFANA_OIDC_CLIENT_SECRET used to ship a fixed
// development placeholder in scripts/zitadel-bootstrap.sh; keeping the check
// here means an .env carried over from that era still gets a fresh secret.
var knownPlaceholderSecrets = map[string]bool{
	"alfheim-grafana-secret": true,
}

// Provision reconciles the Alfheim project and its OIDC applications against
// c, filling in credentials carried over from existing (typically a parsed
// .env) so that re-running it never rotates a secret still in use.
//
// It is idempotent: run twice with the same input, it makes no further
// changes to Zitadel and returns the same Result.
func Provision(ctx context.Context, c Client, in Input, existing map[string]string) (Result, error) {
	if c == nil {
		return Result{}, fmt.Errorf("provisioning: client must not be nil")
	}
	if in.ProjectName == "" {
		return Result{}, fmt.Errorf("provisioning: project name must not be empty")
	}

	projectID, err := c.EnsureProject(ctx, in.ProjectName)
	if err != nil {
		return Result{}, fmt.Errorf("provisioning: ensure project %q: %w", in.ProjectName, err)
	}

	webSpec := in.WebApp
	webSpec.Type = AppTypePublicPKCE
	webSpec.ExistingClientID = existing["ALFHEIM_WEB_CLIENT_ID"]
	webCreds, err := c.EnsureOIDCApp(ctx, projectID, webSpec)
	if err != nil {
		return Result{}, fmt.Errorf("provisioning: ensure app %q: %w", webSpec.Name, err)
	}

	// The native app follows the policy of the optional steps below: fatal on
	// a fresh install, a warning on an existing one.
	var warnings []string
	native, err := ensureNativeApp(ctx, c, projectID, in.NativeApp, existing)
	if err != nil {
		if !isExistingInstall(existing) {
			return Result{}, err
		}
		warnings = append(warnings, NativeAppWarning(err))
	}

	var grafanaCreds Credentials
	if in.Telemetry {
		grafanaCreds, err = ensureGrafanaApp(ctx, c, projectID, in.GrafanaApp, existing)
		if err != nil {
			return Result{}, err
		}
	}

	// Reached on every run (fresh install and update), so an instance that
	// predates this step, or whose policy was re-enabled by hand, is
	// corrected again.
	//
	// On a fresh install a failure aborts. On an existing installation it
	// must never brick the update (the bootstrap PAT may lack the rights),
	// so it becomes a warning with the manual steps instead.
	if err := c.EnsureRegistrationDisabled(ctx); err != nil {
		if !isExistingInstall(existing) {
			return Result{}, fmt.Errorf("provisioning: disable self-registration: %w", err)
		}
		warnings = append(warnings, RegistrationWarning(err))
	}

	// Same policy as above: fatal on a fresh install, a warning on an
	// existing one.
	if err := ensureOperatorAccess(ctx, c, projectID, in.OperatorUserName); err != nil {
		if !isExistingInstall(existing) {
			return Result{}, fmt.Errorf("provisioning: grant Grafana operator access: %w", err)
		}
		warnings = append(warnings, OperatorAccessWarning(err))
	}

	// Same policy again: a social login problem never bricks an update.
	idps, err := ensureIDPs(ctx, c, in.AuthOrigin, in.IDPs)
	if err != nil {
		if !isExistingInstall(existing) {
			return Result{}, fmt.Errorf("provisioning: social login: %w", err)
		}
		warnings = append(warnings, IDPWarning(err))
		idps = nil
	}

	// Same policy again: an e-mail problem never bricks an update.
	var mail *SMTPOutcome
	if out, err := c.EnsureSMTP(ctx, in.SMTP); err != nil {
		if !isExistingInstall(existing) {
			return Result{}, fmt.Errorf("provisioning: smtp: %w", err)
		}
		warnings = append(warnings, SMTPWarning(err))
	} else {
		mail = &out
	}

	// Same policy again: plugin actions are optional and never brick an update.
	integrations, err := ensureIntegrationsUser(ctx, c, in.IntegrationsUser, existing)
	if err != nil {
		if !isExistingInstall(existing) {
			return Result{}, fmt.Errorf("provisioning: integrations user: %w", err)
		}
		warnings = append(warnings, IntegrationsWarning(err))
	}

	if in.Tokens != (TokenLifetimes{}) {
		if err := c.EnsureTokenLifetimes(ctx, in.Tokens); err != nil {
			if !isExistingInstall(existing) {
				return Result{}, fmt.Errorf("provisioning: token lifetimes: %w", err)
			}
			warnings = append(warnings, TokenLifetimesWarning(err))
		}
	}

	return Result{
		Integrations:    integrations,
		SMTP:            mail,
		IDPs:            idps,
		Warnings:        warnings,
		ProjectID:       projectID,
		WebClientID:     webCreds.ClientID,
		NativeClientID:  native,
		GrafanaClientID: grafanaCreds.ClientID,
		GrafanaSecret:   grafanaCreds.ClientSecret,
	}, nil
}

// ensureGrafanaApp reconciles Grafana's confidential OIDC client, reusing the
// secret .env already holds unless it is a known placeholder.
func ensureGrafanaApp(
	ctx context.Context, c Client, projectID string, spec AppSpec, existing map[string]string,
) (Credentials, error) {
	spec.Type = AppTypeConfidentialWeb
	spec.ExistingClientID = existing["GRAFANA_OIDC_CLIENT_ID"]
	spec.ExistingClientSecret = existing["GRAFANA_OIDC_CLIENT_SECRET"]
	if knownPlaceholderSecrets[spec.ExistingClientSecret] {
		spec.ExistingClientSecret = ""
	}
	creds, err := c.EnsureOIDCApp(ctx, projectID, spec)
	if err != nil {
		return Credentials{}, fmt.Errorf("provisioning: ensure app %q: %w", spec.Name, err)
	}
	return creds, nil
}

// EnvUpdates returns the .env values r provisioned. The Grafana client is
// only included when it was reconciled, so turning telemetry off never
// blanks credentials a later re-enable can reuse.
func (r Result) EnvUpdates() map[string]string {
	out := map[string]string{
		"ZITADEL_PROJECT_ID":    r.ProjectID,
		"OIDC_AUDIENCE":         r.ProjectID,
		"ALFHEIM_WEB_CLIENT_ID": r.WebClientID,
	}
	if r.NativeClientID != "" {
		out[NativeClientIDEnvKey] = r.NativeClientID
	}
	if r.GrafanaClientID != "" {
		out["GRAFANA_OIDC_CLIENT_ID"] = r.GrafanaClientID
		out["GRAFANA_OIDC_CLIENT_SECRET"] = r.GrafanaSecret
	}
	for _, idp := range r.IDPs {
		out[FingerprintEnvKey(idp.Kind)] = idp.Fingerprint
	}
	if r.SMTP != nil {
		out[SMTPFingerprintEnvKey] = r.SMTP.Fingerprint
	}
	if r.Integrations.ClientID != "" {
		out[IntegrationsPrincipalEnvKey] = r.Integrations.UserID
		out[IntegrationsClientIDEnvKey] = r.Integrations.ClientID
		out[IntegrationsClientSecretEnvKey] = r.Integrations.ClientSecret
	}
	return out
}

// ensureOperatorAccess reconciles everything Grafana's role mapping needs:
// role assertion on the project, the alfheim_operator role, and its grant to
// the initial administrator.
func ensureOperatorAccess(ctx context.Context, c Client, projectID, userName string) error {
	if err := c.EnsureRoleAssertion(ctx, projectID); err != nil {
		return fmt.Errorf("enable role assertion: %w", err)
	}
	if err := c.EnsureProjectRole(ctx, projectID, OperatorRole); err != nil {
		return fmt.Errorf("create role %q: %w", OperatorRole.Key, err)
	}
	if userName == "" {
		return nil
	}
	if err := c.GrantProjectRole(ctx, projectID, userName, OperatorRole.Key); err != nil {
		return fmt.Errorf("grant role %q to %q: %w", OperatorRole.Key, userName, err)
	}
	return nil
}

// BuildInput assembles the Input for the Alfheim stack from the rendered
// onboarding values, so callers do not have to hand-assemble redirect URI
// lists. baseURL must not have a trailing slash (as onboarding.Config.BaseURL
// never does).
func BuildInput(projectName, baseURL string, devMode bool, appSlugs []string) Input {
	redirects := make([]string, 0, len(appSlugs)+1)
	redirects = append(redirects, baseURL+"/")
	for _, slug := range appSlugs {
		redirects = append(redirects, baseURL+"/"+slug+"/")
	}

	return Input{
		ProjectName: projectName,
		WebApp: AppSpec{
			Name:                   "Alfheim Web",
			RedirectURIs:           redirects,
			PostLogoutRedirectURIs: redirects,
			DevMode:                devMode,
		},
		IntegrationsUser: MachineUserSpec{
			UserName:    IntegrationsUserName,
			Name:        "Alfheim integrations",
			Description: "Acts for households on behalf of enabled plugins (service principal)",
		},
		GrafanaApp: AppSpec{
			Name:                   "Grafana",
			RedirectURIs:           []string{baseURL + "/grafana/login/generic_oauth"},
			PostLogoutRedirectURIs: []string{baseURL + "/grafana/login"},
			DevMode:                devMode,
		},
		NativeApp: NativeAppSpec(devMode),
		Tokens:    DefaultTokenLifetimes,
	}
}

// AppSlugs is the fixed list of application frontends that share the web
// client, in the order redirect URIs are generated. It mirrors the basePath
// each app's next.config.ts/.js declares. "household" is the Tier-1 core
// household & roles frontend (core/household, basePath /household). New
// slugs are appended, so a Day-2 re-provisioning only adds redirect URIs.
var AppSlugs = []string{
	"pantry", "shopping", "chores", "maintenance",
	"budget", "chat", "workout", "library", "household",
}

// isExistingInstall reports whether existing (a parsed .env) already carries
// a provisioned web client, which a fresh install's .env never does: it holds
// empty or the __PROVISIONED__ placeholder until the first provisioning run.
func isExistingInstall(existing map[string]string) bool {
	id := strings.TrimSpace(existing["ALFHEIM_WEB_CLIENT_ID"])
	return id != "" && id != "__PROVISIONED__"
}

// RegistrationWarning is the operator-facing message for a login policy that
// could not be locked down, including the manual steps.
func RegistrationWarning(cause error) string {
	return fmt.Sprintf("WARNING: Zitadel self-registration may still be ENABLED: %v\n"+
		"  Anyone who can reach the login page may be able to register an account. Disable it manually:\n"+
		"    1. Zitadel console -> Default settings -> Login behavior and security -> uncheck \"User registration allowed\".\n"+
		"    2. Organization -> Settings -> Login behavior and security -> uncheck \"User registration allowed\"\n"+
		"       (only if the organization has its own login policy).\n"+
		"  Re-run alfheim-setup update (or provision) with a PAT that has IAM_OWNER rights to apply it automatically.", cause)
}

// OperatorAccessWarning is the operator-facing message for a Grafana operator
// role that could not be created or granted, including the manual steps.
func OperatorAccessWarning(cause error) string {
	return fmt.Sprintf("WARNING: the Zitadel role %q could not be set up: %v\n"+
		"  Without it nobody can sign in to Grafana through Zitadel (the local Grafana admin still works). Fix it manually:\n"+
		"    1. Zitadel console -> Projects -> Alfheim -> Roles -> New: key %q.\n"+
		"    2. Projects -> Alfheim -> Authorizations -> New: select your user and tick the role.\n"+
		"  See docs/en/how-to/grafana-access.md. Re-run alfheim-setup update to retry automatically.",
		OperatorRoleKey, cause, OperatorRoleKey)
}

// IDPWarning is the operator-facing message for social login providers that
// could not be reconciled on an existing installation.
func IDPWarning(cause error) string {
	return fmt.Sprintf("WARNING: social login could not be configured in Zitadel: %v\n"+
		"  Sign-in with an existing password still works. Check the provider credentials in .env and\n"+
		"  re-run alfheim-setup update (or provision) with a PAT that has IAM_OWNER rights.\n"+
		"  See docs/en/how-to/social-login.md.", cause)
}
