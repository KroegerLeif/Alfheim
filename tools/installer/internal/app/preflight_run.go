package app

import (
	"context"
	"errors"
	"fmt"
	"runtime"

	"alfheim/installer/internal/features/onboarding"
	"alfheim/installer/internal/features/preflight"
	"alfheim/installer/internal/features/tls"
	"alfheim/installer/internal/shared/paths"
)

// PreflightInput is what the preflight checks know about one run.
type PreflightInput struct {
	// Layout is the installation root, which must not change before the
	// preflight passes.
	Layout paths.Layout
	// Staged is where .env and the Caddyfile were rendered.
	Staged paths.Layout
	// Profiles are the compose profiles of the enabled apps.
	Profiles   []string
	Onboarding onboarding.Config
	TLS        tls.Config
	// DryRun limits the checks to those that need neither the Docker daemon
	// nor the network.
	DryRun bool
}

// PreflightChecks builds the checks for one run.
type PreflightChecks func(in PreflightInput) []preflight.Check

// preflightChecks returns the configured builder, defaulting to every check.
func (a *App) preflightChecks() PreflightChecks {
	if a.PreflightChecks != nil {
		return a.PreflightChecks
	}
	return a.defaultPreflightChecks
}

// defaultPreflightChecks are the real checks: the DNS provider token, the
// files compose.prod.yaml needs, the compose configuration with the staged
// .env, the images for this host's platform and the free disk space.
func (a *App) defaultPreflightChecks(in PreflightInput) []preflight.Check {
	compose := preflight.Compose{
		Runner: a.Runner, Root: in.Layout.Root, File: in.Layout.ComposeFile(),
		EnvFile: in.Staged.EnvFile(), Profiles: in.Profiles,
	}
	files := append(preflight.RequiredFiles(in.Layout.Root, in.Profiles), in.Staged.Caddyfile())

	checks := a.dnsChecks(in)
	checks = append(checks, preflight.FilesCheck{Files: files})
	if in.DryRun {
		// A dry run renders configuration on any machine; compose config
		// only needs the docker CLI, not a daemon.
		if _, err := a.Runner.LookPath("docker"); err == nil {
			checks = append(checks, preflight.ComposeConfigCheck{Compose: compose})
		}
		return checks
	}
	return append(checks,
		preflight.ComposeConfigCheck{Compose: compose},
		// Containers always run Linux, also under Docker Desktop on macOS.
		preflight.ImageManifestCheck{Compose: compose, Platform: "linux/" + runtime.GOARCH},
		preflight.DiskSpaceCheck{Runner: a.Runner, MinFree: preflight.MinFreeBytes, Log: a.Stdout},
	)
}

// dnsChecks is the DNS provider token check for the DNS-01 strategies. A dry
// run skips it, since it only renders configuration.
func (a *App) dnsChecks(in PreflightInput) []preflight.Check {
	if in.DryRun || !in.TLS.Strategy.UsesDNSChallenge() {
		return nil
	}
	dns := a.DNSPreflight
	if dns == nil {
		dns = tls.DNSPreflight{}
	}
	return []preflight.Check{preflight.DNSCheck{
		Preflight: dns, Config: in.TLS, Hosts: ingressHosts(in.Onboarding), Warn: a.Stderr,
	}}
}

// runPreflight runs every check and reports all failures at once. A dry run
// reports them as warnings and continues, like checkHost does.
func (a *App) runPreflight(ctx context.Context, in PreflightInput) error {
	err := preflight.Preflight{Checks: a.preflightChecks()(in), Log: a.Stdout}.Run(ctx)
	var failed *preflight.Failed
	if !errors.As(err, &failed) {
		return err
	}
	if in.DryRun {
		for _, p := range failed.Problems {
			fmt.Fprintf(a.Stderr, "Warning: %s: %v\n", p.Check, p.Err)
		}
		fmt.Fprintln(a.Stderr, "Continuing anyway because this is a dry run.")
		return nil
	}
	return fmt.Errorf("alfheim-setup: %w\nNothing was written to %s. Fix these problems and run alfheim-setup again",
		failed, in.Layout.Root)
}
