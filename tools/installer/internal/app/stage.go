package app

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"

	"alfheim/installer/internal/features/apps"
	"alfheim/installer/internal/features/datapaths"
	"alfheim/installer/internal/features/onboarding"
	"alfheim/installer/internal/features/security"
	"alfheim/installer/internal/features/smtp"
	"alfheim/installer/internal/features/sociallogin"
	"alfheim/installer/internal/features/templating"
	"alfheim/installer/internal/features/tls"
	"alfheim/installer/internal/shared/envfile"
	"alfheim/installer/internal/shared/paths"
)

// stagedConfig is a configuration rendered outside the installation root,
// waiting for the preflight to pass before it is written there (issue #451).
type stagedConfig struct {
	// layout is the staging directory; its .env and Caddyfile sit where they
	// will sit under the installation root.
	layout paths.Layout
	model  templating.Model
	set    apps.Set
}

// stageConfiguration generates secrets and renders .env and the Caddyfile
// into a fresh temporary directory, never into the installation root. Values
// an earlier run left in the root's .env (secrets, provisioned credentials,
// operator tuning) are carried forward, and the same repairs `update` applies
// to an existing .env are applied, so the staged file is exactly what an
// upgraded installation would run with.
func (a *App) stageConfiguration(
	layout paths.Layout, on onboarding.Config, tlsCfg tls.Config, dataPaths datapaths.Paths, set apps.Set,
	social sociallogin.Settings, mail smtp.Settings,
) (stagedConfig, error) {
	existing := map[string]string{}
	if previous, err := envfile.ParseFile(layout.EnvFile()); err == nil {
		existing = previous
	} else if !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(a.Stderr, "Warning: could not read the existing .env: %v\n", err)
	}

	secrets, err := security.GenerateAll(security.NewGenerator(), existing)
	if err != nil {
		return stagedConfig{}, err
	}
	renderer, err := templating.NewRenderer()
	if err != nil {
		return stagedConfig{}, err
	}

	prefix := "alfheim-stage-*"
	if a.Options.DryRun {
		prefix = "alfheim-dry-run-*"
	}
	// MkdirTemp creates the directory owner-only, which the secrets need.
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return stagedConfig{}, fmt.Errorf("alfheim-setup: create a staging directory: %w", err)
	}
	staged := stagedConfig{layout: paths.Layout{Root: dir}, set: set}
	staged.model = templating.Model{
		Onboarding: on,
		TLS:        tlsCfg,
		Secrets:    secrets,
		Version:    orUnknown(a.Build.Version),
		Generated:  a.now(),
		// A value from an earlier run wins: it may have been set by hand.
		DockerSocketGID: a.dockerSocketGID(existing),
		DataPaths:       dataPaths,
		SocialLogin:     social,
		SMTP:            mail,
		DisabledApps:    set.Disabled(),
		// OTEL_ENABLED follows the telemetry module of the enabled set, so
		// the rendered .env and the /grafana route never disagree.
		Telemetry: set.Has(apps.Telemetry),
	}
	if err := renderer.WriteAll(staged.layout, staged.model); err != nil {
		return staged, err
	}

	env := staged.layout.EnvFile()
	// env.tmpl renders COMPOSE_PROFILES for every app; record the actual set
	// (ALFHEIM_ENABLED_APPS, its profiles and OTEL_ENABLED for the telemetry
	// choice) before any compose call.
	if err := envfile.Update(env, apps.EnvValues(set, true)); err != nil {
		return staged, fmt.Errorf("alfheim-setup: record the enabled apps: %w", err)
	}
	// env.tmpl renders the Zitadel-provisioned keys empty or as the
	// __PROVISIONED__ placeholder, since provisioning runs after rendering.
	// Carry forward whatever an earlier run provisioned, the same way
	// GenerateAll carries forward secrets, or --reconfigure would silently
	// discard a working Grafana secret and force a full re-provision.
	if provisioned := carryForwardProvisioned(existing); len(provisioned) > 0 {
		if err := envfile.Update(env, provisioned); err != nil {
			return staged, fmt.Errorf("alfheim-setup: carry forward provisioned Zitadel credentials: %w", err)
		}
	}
	// Optional keys an operator added by hand (gateway rate limits) are not
	// in env.tmpl at all, so a re-render would drop them just as silently.
	if tuned := carryForwardOperatorTuned(existing); len(tuned) > 0 {
		if err := envfile.Update(env, tuned); err != nil {
			return staged, fmt.Errorf("alfheim-setup: carry forward operator-tuned settings: %w", err)
		}
	}
	if err := a.repairStagedEnv(env, staged.model); err != nil {
		return staged, err
	}

	fmt.Fprintf(a.Stdout, "Rendered the configuration for: %s\n", strings.Join(set.Names(), ", "))
	return staged, nil
}

// repairStagedEnv applies the repairs `update` makes to an existing .env
// (planEnvRepairs and the bootstrap PAT expiry) to the staged file, without
// a backup since nothing outside the staging directory changes. The Docker
// socket group was already detected, and any failure reported, during the
// render, so it is not detected a second time here.
func (a *App) repairStagedEnv(path string, model templating.Model) error {
	env, err := envfile.ParseFile(path)
	if err != nil {
		return fmt.Errorf("alfheim-setup: read the rendered .env: %w", err)
	}
	planned := maps.Clone(env)
	if strings.TrimSpace(planned[dockerSocketGIDKey]) == "" {
		planned[dockerSocketGIDKey] = "reported-during-render"
	}
	repairs, warnings := planEnvRepairs(planned, detectDockerSocketGID)
	if r, ok := bootstrapPATExpiryRepair(env, model.Generated); ok {
		repairs = append(repairs, r)
	}
	for _, w := range warnings {
		fmt.Fprintln(a.Stderr, w)
	}
	if len(repairs) == 0 {
		return nil
	}
	kv := make(map[string]string, len(repairs))
	for _, r := range repairs {
		kv[r.key] = r.to
	}
	if err := envfile.Update(path, kv); err != nil {
		return fmt.Errorf("alfheim-setup: repair the rendered .env: %w", err)
	}
	for _, r := range repairs {
		// Values may be secrets, so only the key is named.
		fmt.Fprintf(a.Stdout, "Repaired the rendered .env: %s\n", r.key)
	}
	return nil
}
