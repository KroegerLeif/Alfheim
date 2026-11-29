package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alfheim/installer/internal/features/preflight"
	"alfheim/installer/internal/shared/paths"
	"alfheim/installer/internal/shared/runner"
)

// failingCheck is a preflight check that always fails with err.
type failingCheck struct {
	name string
	err  error
}

func (f failingCheck) Name() string              { return f.name }
func (f failingCheck) Run(context.Context) error { return f.err }

func internalOptions(root string) *Options {
	return &Options{
		NonInteractive: true, InstallDir: root,
		Domain: "example.com", TLSStrategy: "internal", AdminEmail: "ops@example.com",
	}
}

func TestPreflightReportsEveryProblemAndLeavesTheRootUntouched(t *testing.T) {
	root := t.TempDir()
	rec := healthyDocker()
	app, _, stderr := newTestApp(t, internalOptions(root), rec, nil)
	var seen PreflightInput
	app.PreflightChecks = func(in PreflightInput) []preflight.Check {
		seen = in
		return []preflight.Check{
			failingCheck{"files", errors.Join(errors.New("compose.prod.yaml is missing"),
				errors.New("init-multiple-dbs.sh is missing"))},
			failingCheck{"images", errors.New("caddy has no linux/arm64 image")},
			failingCheck{"disk", errors.New("1.0 GiB free")},
		}
	}

	if code := app.Run(context.Background()); code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	for _, want := range []string{
		"preflight found 4 problem(s)", "compose.prod.yaml is missing", "init-multiple-dbs.sh is missing",
		"no linux/arm64 image", "1.0 GiB free", "Nothing was written to " + root,
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("the installation root was changed: %v", entries)
	}
	for _, c := range rec.CallStrings() {
		if strings.Contains(c, " up ") || strings.Contains(c, " pull") {
			t.Errorf("a container command ran before the preflight passed: %s", c)
		}
	}
	if strings.Contains(stderr.String(), "This run wrote") {
		t.Error("a reset command was offered although nothing was written")
	}
	// The checks see the staged .env, never the root's.
	if seen.Staged.Root == root || !strings.HasPrefix(seen.Staged.EnvFile(), seen.Staged.Root) {
		t.Errorf("checks got staging %q for root %q", seen.Staged.Root, root)
	}
	if _, err := os.Stat(seen.Staged.Root); !os.IsNotExist(err) {
		t.Errorf("the staging directory %s was left behind: %v", seen.Staged.Root, err)
	}
}

func TestDryRunReportsPreflightProblemsAsWarnings(t *testing.T) {
	opts := internalOptions(t.TempDir())
	opts.DryRun = true
	app, stdout, stderr := newTestApp(t, opts, healthyDocker(), nil)
	app.PreflightChecks = func(PreflightInput) []preflight.Check {
		return []preflight.Check{failingCheck{"files", errors.New("compose.prod.yaml is missing")}}
	}

	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d", code)
	}
	if !strings.Contains(stderr.String(), "Warning: files: compose.prod.yaml is missing") {
		t.Errorf("stderr = %q", stderr.String())
	}
	if !strings.Contains(stdout.String(), "[2/2] Preflight") {
		t.Errorf("stdout lacks the stage indicator:\n%s", stdout.String())
	}
}

func TestDefaultPreflightChecks(t *testing.T) {
	root := t.TempDir()
	app, _, _ := newTestApp(t, dnsInstallOptions(root), healthyDocker(), nil)
	on, tlsCfg, err := app.configure(app.layoutFor(t))
	if err != nil {
		t.Fatal(err)
	}
	in := PreflightInput{Layout: app.layoutFor(t), Staged: app.layoutFor(t), Onboarding: on, TLS: tlsCfg}

	names := checkNames(app.defaultPreflightChecks(in))
	if strings.Join(names, ",") != "dns,files,compose,images,disk" {
		t.Errorf("real run checks = %v", names)
	}

	in.DryRun = true
	if got := checkNames(app.defaultPreflightChecks(in)); strings.Join(got, ",") != "files,compose" {
		t.Errorf("dry run checks = %v", got)
	}

	noDocker := runner.NewRecording(nil)
	noDocker.StrictLookPath = true
	app.Runner = noDocker
	if got := checkNames(app.defaultPreflightChecks(in)); strings.Join(got, ",") != "files" {
		t.Errorf("dry run checks without docker = %v", got)
	}
	if app.preflightChecks() == nil {
		t.Error("no preflight builder")
	}
}

// layoutFor returns the test app's installation layout.
func (a *App) layoutFor(t *testing.T) paths.Layout {
	t.Helper()
	l, err := paths.New(a.Options.InstallDir)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func checkNames(checks []preflight.Check) []string {
	out := make([]string, len(checks))
	for i, c := range checks {
		out[i] = c.Name()
	}
	return out
}

func TestInstallStageCount(t *testing.T) {
	root := filepath.Join(t.TempDir(), "x")
	app, stdout, _ := newTestApp(t, internalOptions(root), healthyDocker(), nil)
	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d", code)
	}
	for _, want := range []string{"[1/6] Rendering", "[2/6] Preflight", "[3/6] Writing", "[4/6] Edge & Identity",
		"[5/6] Provisioning Zitadel", "[6/6] Core & application stack"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout lacks %q", want)
		}
	}
}
