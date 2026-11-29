package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFailureAfterWritingPrintsTheFilesAndTheResetCommand(t *testing.T) {
	root := t.TempDir()
	app, _, stderr := newTestApp(t, internalOptions(root), healthyDocker(), nil)
	app.Provisioner = &stubProvisioner{err: errors.New("zitadel refused the PAT")}

	if code := app.Run(context.Background()); code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	out := stderr.String()
	for _, want := range []string{
		"zitadel refused the PAT",
		"This run wrote these files into " + root,
		"  - .env\n", "  - infrastructure/caddy/Caddyfile\n",
		"  - infrastructure/caddy/pki/root.crt\n", "  - infrastructure/caddy/pki/root.key\n",
		"  - infrastructure/ca/alfheim-root-ca.crt\n",
		"cd " + root + " && docker compose -f compose.prod.yaml down -v --remove-orphans && rm -f -- .env " +
			"infrastructure/caddy/Caddyfile infrastructure/caddy/pki/root.crt",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stderr lacks %q:\n%s", want, out)
		}
	}
}

func TestFailedReconfigureOffersToRestoreThePreviousFiles(t *testing.T) {
	root := t.TempDir()
	first, _, _ := newTestApp(t, internalOptions(root), healthyDocker(), nil)
	if code := first.Run(context.Background()); code != ExitOK {
		t.Fatalf("first install exit code = %d", code)
	}
	previous, err := os.ReadFile(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatal(err)
	}

	opts := internalOptions(root)
	opts.Reconfigure = true
	app, _, stderr := newTestApp(t, opts, healthyDocker(), nil)
	app.Provisioner = &stubProvisioner{err: errors.New("provisioning failed")}
	if code := app.Run(context.Background()); code != ExitFailure {
		t.Fatalf("reconfigure exit code = %d", code)
	}

	out := stderr.String()
	if !strings.Contains(out, "To restore the configuration from before this run:") ||
		strings.Contains(out, "down -v") {
		t.Fatalf("stderr = %s", out)
	}
	backup := filepath.Join(root, ".alfheim-backups", "20260301T000000Z", ".env")
	if !strings.Contains(out, "cp -p .alfheim-backups/20260301T000000Z/.env .env") {
		t.Errorf("stderr lacks the restore of .env:\n%s", out)
	}
	saved, err := os.ReadFile(backup)
	if err != nil {
		t.Fatalf("the previous .env was not backed up: %v", err)
	}
	// Provisioning rewrites .env after the first run, so compare the backup
	// with what the root held before the reconfigure started.
	if string(saved) != string(previous) {
		t.Error("the backup differs from the .env before the reconfigure")
	}
	// The reused root CA was not written by this run and must not be reset.
	if strings.Contains(out, "root.key") {
		t.Errorf("the reused root CA was offered for removal:\n%s", out)
	}
}
