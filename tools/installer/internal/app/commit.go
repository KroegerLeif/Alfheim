package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"alfheim/installer/internal/features/recovery"
	"alfheim/installer/internal/features/templating"
	"alfheim/installer/internal/features/tls"
	"alfheim/installer/internal/features/updater"
	"alfheim/installer/internal/shared/assets"
	"alfheim/installer/internal/shared/paths"
)

// generatedFiles are the files a run renders into the installation root, as
// assets so updater.Backup can copy the previous versions first.
var generatedFiles = append([]assets.Asset{{Name: ".env", Dest: ".env", Mode: 0o600}}, assets.GeneratedAssets...)

// commitConfiguration writes the staged files into the installation root,
// after the preflight passed. Files it overwrites are backed up first, and
// every file written is recorded in the returned journal, so a later failure
// can name them and print the command that undoes the run. The internal TLS
// strategy's root CA is created here as well, since it is written into the
// root too.
func (a *App) commitConfiguration(layout paths.Layout, staged stagedConfig) (templating.Model, *recovery.Journal, error) {
	model := staged.model
	journal := &recovery.Journal{Root: layout.Root, ComposeFile: layout.ComposeFile()}
	_, err := os.Stat(layout.EnvFile())
	switch {
	case errors.Is(err, fs.ErrNotExist):
		journal.Fresh = true
	case err != nil:
		return model, nil, fmt.Errorf("alfheim-setup: check %s: %w", layout.EnvFile(), err)
	}

	var existing []assets.Asset
	for _, f := range generatedFiles {
		if _, err := os.Stat(filepath.Join(layout.Root, f.Dest)); err == nil {
			existing = append(existing, f)
		}
	}
	backedUp := map[string]bool{}
	if len(existing) > 0 {
		dir, err := updater.Backup(layout.Root, existing, a.now())
		if err != nil {
			return model, nil, fmt.Errorf("alfheim-setup: back up the previous configuration: %w", err)
		}
		journal.BackupDir = dir
		for _, f := range existing {
			backedUp[f.Dest] = true
		}
	}

	if err := layout.EnsureDirs(); err != nil {
		return model, journal, err
	}
	for _, f := range generatedFiles {
		src := filepath.Join(staged.layout.Root, f.Dest)
		dst := filepath.Join(layout.Root, f.Dest)
		if err := copyFile(src, dst, f.Mode); err != nil {
			return model, journal, err
		}
		journal.Wrote(dst, backedUp[f.Dest])
		fmt.Fprintf(a.Stdout, "Wrote %s\n", dst)
	}

	// The internal strategy's Caddyfile signs with a root CA that must exist
	// before Caddy starts. It is created once and reused on every later run
	// (including --reconfigure), so an imported root stays trusted.
	if model.TLS.Strategy == tls.StrategyInternal {
		ca, err := a.ensureLocalCA(layout, model)
		if err != nil {
			return model, journal, err
		}
		model.TLS.LocalCA = &ca
		if ca.Created {
			for _, path := range []string{ca.CertFile, ca.KeyFile, ca.TrustFile} {
				journal.Wrote(path, false)
			}
		}
	}

	// Files the stack creates later in a fresh install belong to this run too.
	journal.Watch(layout.ZitadelPATFile())
	journal.Watch(layout.ZitadelProvisionerKeyFile())
	return model, journal, nil
}

// ensureLocalCA creates or reuses the internal strategy's root CA under the
// given layout and reports which.
func (a *App) ensureLocalCA(layout paths.Layout, model templating.Model) (tls.LocalCA, error) {
	ca, err := tls.EnsureLocalCA(layout, model.Onboarding.BaseDomain, a.now())
	if err != nil {
		return ca, err
	}
	verb := "Reusing"
	if ca.Created {
		verb = "Generated"
	}
	fmt.Fprintf(a.Stdout, "%s local root CA %s (SHA-256 %s)\n", verb, ca.CertFile, ca.Fingerprint)
	return ca, nil
}

// copyFile writes src to dst with perm, also tightening the mode of a dst
// that already exists (WriteFile keeps an existing file's mode).
func copyFile(src, dst string, perm os.FileMode) error {
	content, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("alfheim-setup: read staged %s: %w", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("alfheim-setup: create directory for %s: %w", dst, err)
	}
	if err := os.WriteFile(dst, content, perm); err != nil {
		return fmt.Errorf("alfheim-setup: write %s: %w", dst, err)
	}
	if err := os.Chmod(dst, perm); err != nil {
		return fmt.Errorf("alfheim-setup: set permissions on %s: %w", dst, err)
	}
	return nil
}
