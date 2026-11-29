package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"alfheim/installer/internal/features/onboarding"
	"alfheim/installer/internal/features/provisioning"
	"alfheim/installer/internal/features/tls"
	"alfheim/installer/internal/shared/envfile"
	"alfheim/installer/internal/shared/paths"
	"alfheim/installer/internal/shared/runner"
	"alfheim/installer/internal/shared/system"
)

// stubInspector reports a ready host without touching the build machine. The
// real inspector binds ports 80 and 443 to probe them, which is not available
// on a shared CI runner and is not what these tests are exercising.
type stubInspector struct {
	report system.Report
	err    error
}

func (s stubInspector) Inspect(context.Context) (system.Report, error) {
	return s.report, s.err
}

// unpreparedHost is the inspection outcome of a machine without Docker.
func unpreparedHost() stubInspector {
	return stubInspector{report: system.Report{OS: "linux", Arch: "amd64"}}
}

// readyHost is the inspection outcome of a machine that can run an install.
func readyHost() stubInspector {
	return stubInspector{report: system.Report{
		DockerInstalled: true,
		DaemonRunning:   true,
		ComposeV2:       true,
		ComposeVersion:  "2.29.0",
		Port80Free:      true,
		Port443Free:     true,
		OS:              "linux",
		Arch:            "amd64",
	}}
}

// stubWizard answers the forms without a terminal.
type stubWizard struct {
	on     onboarding.Config
	tls    tls.Config
	runErr error
}

func (s *stubWizard) Run(on *onboarding.Config, tlsCfg *tls.Config) error {
	if s.runErr != nil {
		return s.runErr
	}
	*on = s.on
	*tlsCfg = s.tls
	return nil
}

// stubProvisioner answers Zitadel provisioning without a live Zitadel or the
// PAT wait, which a live DefaultProvisioner would otherwise block real time
// on for every test that reaches runBootstrap.
type stubProvisioner struct {
	result provisioning.Result
	err    error
	calls  int
}

func (s *stubProvisioner) Provision(
	context.Context, paths.Layout, onboarding.Config, map[string]string,
) (provisioning.Result, error) {
	s.calls++
	if s.err != nil {
		return provisioning.Result{}, s.err
	}
	if !reflect.DeepEqual(s.result, provisioning.Result{}) {
		return s.result, nil
	}
	return provisioning.Result{
		ProjectID: "test-project-id", WebClientID: "test-web-client",
		GrafanaClientID: "test-grafana-client", GrafanaSecret: "test-grafana-secret",
	}, nil
}

// healthyDocker scripts a host and stack where everything succeeds.
func healthyDocker() *runner.RecordingRunner {
	rec := runner.NewRecording(map[string]runner.Result{
		"docker info --format {{.ServerVersion}}": {ExitCode: 0, Stdout: "27.0.1\n"},
		"docker compose version --short":          {ExitCode: 0, Stdout: "2.29.1\n"},
	})
	rec.Fallback = runner.Result{ExitCode: 0, Stdout: "running|healthy\n"}
	return rec
}

func newTestApp(t *testing.T, opts *Options, rec runner.Runner, wiz Wizard) (*App, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	app := &App{
		Options:      opts,
		Build:        BuildInfo{Version: "v1.0.0-test", Commit: "abc123", Date: "2026-03-01"},
		Runner:       rec,
		Wizard:       wiz,
		Stdout:       &stdout,
		Stderr:       &stderr,
		Now:          func() time.Time { return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) },
		Inspector:    readyHost(),
		Provisioner:  &stubProvisioner{},
		DNSPreflight: &stubPreflight{},
		CertWaiter:   &stubCertWaiter{},
		// Simulate running as root, like a fresh install on a Proxmox LXC,
		// so tests do not depend on the test runner's real uid or on being
		// able to chown anything.
		MachineKeyPreparer: MachineKeyPreparer{
			Geteuid: func() int { return 0 },
			Chown:   func(string, int, int) error { return nil },
		},
	}
	// Test roots hold no compose.prod.yaml and the recording runner knows no
	// registry, so only the DNS check (driven by DNSPreflight) runs here; the
	// other checks have their own tests in features/preflight.
	app.PreflightChecks = app.dnsChecks
	return app, &stdout, &stderr
}

func TestRunVersion(t *testing.T) {
	app, stdout, _ := newTestApp(t, &Options{ShowVersion: true}, healthyDocker(), nil)
	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d, want %d", code, ExitOK)
	}
	if !strings.Contains(stdout.String(), "v1.0.0-test") {
		t.Fatalf("stdout = %q, want the version", stdout.String())
	}
}

func TestBuildInfoFallsBackToDev(t *testing.T) {
	if got := (BuildInfo{}).String(); !strings.Contains(got, "dev") {
		t.Fatalf("BuildInfo{} = %q, want a dev fallback", got)
	}
}

func TestRunHeadlessDryRunWritesElsewhere(t *testing.T) {
	root := t.TempDir()
	opts := &Options{
		DryRun: true, NonInteractive: true, InstallDir: root,
		Domain: "example.com", TLSStrategy: "internal", AdminEmail: "ops@example.com",
	}
	app, stdout, _ := newTestApp(t, opts, healthyDocker(), nil)

	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stdout=%s", code, ExitOK, stdout.String())
	}
	// A dry run must not touch the installation root.
	if _, err := os.Stat(filepath.Join(root, ".env")); err == nil {
		t.Fatal("a dry run must not write into the installation root")
	}
	if !strings.Contains(stdout.String(), "Dry run complete") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRunHeadlessFullInstall(t *testing.T) {
	root := t.TempDir()
	opts := &Options{
		NonInteractive: true, InstallDir: root,
		Domain: "example.com", TLSStrategy: "internal", AdminEmail: "ops@example.com",
	}
	rec := healthyDocker()
	app, stdout, _ := newTestApp(t, opts, rec, nil)

	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d; stdout=%s", code, stdout.String())
	}

	// The generated files must land in the installation root.
	vars, err := envfile.ParseFile(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatalf("the .env was not written: %v", err)
	}
	if len(vars["ZITADEL_MASTERKEY"]) != 32 {
		t.Errorf("masterkey = %q, want 32 characters", vars["ZITADEL_MASTERKEY"])
	}
	if _, err := os.Stat(filepath.Join(root, "infrastructure", "caddy", "Caddyfile")); err != nil {
		t.Errorf("the Caddyfile was not written: %v", err)
	}
	// The completion marker turns the next run into a Day-2 update.
	if _, err := os.Stat(filepath.Join(root, ".alfheim.installed")); err != nil {
		t.Errorf("the installation marker was not written: %v", err)
	}

	calls := rec.CallStrings()
	compose := filepath.Join(root, "compose.prod.yaml")
	if !containsString(calls, "docker compose -f "+compose+" up -d postgres-core caddy zitadel") {
		t.Errorf("phase 1 was not started; calls = %v", calls)
	}
	if !containsString(calls, "docker compose -f "+compose+" up -d") {
		t.Errorf("phase 2 was not started; calls = %v", calls)
	}
	// On a fresh volume the Postgres entrypoint runs the init script itself;
	// running it again concurrently would race the entrypoint.
	for _, c := range calls {
		if strings.Contains(c, "init-multiple-dbs.sh") {
			t.Errorf("a fresh install must not re-run the database init script: %s", c)
		}
	}
	// The new household service's secrets are generated on Day 1.
	if len(vars["ALFHEIM_INTERNAL_TOKEN"]) != 64 || vars["HOUSEHOLD_POSTGRES_PASSWORD"] == "" {
		t.Errorf("household secrets were not generated: token=%q password=%q",
			vars["ALFHEIM_INTERNAL_TOKEN"], vars["HOUSEHOLD_POSTGRES_PASSWORD"])
	}
}

const ensureDatabasesSuffix = " exec -T postgres-core bash /docker-entrypoint-initdb.d/init-multiple-dbs.sh"

func TestUpdateBackfillsNewSecretsAndEnsuresDatabases(t *testing.T) {
	root := t.TempDir()
	// An installation from before the household service existed.
	env := "DOMAIN=old.example.com\nPOSTGRES_PASSWORD=keep-me\nDASHBOARD_POSTGRES_PASSWORD=keep-dash\n"
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".alfheim.installed"), []byte("version=v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := healthyDocker()
	app, stdout, _ := newTestApp(t, &Options{InstallDir: root}, rec, nil)
	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d; stdout=%s", code, stdout.String())
	}

	vars, err := envfile.ParseFile(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if vars["POSTGRES_PASSWORD"] != "keep-me" || vars["DASHBOARD_POSTGRES_PASSWORD"] != "keep-dash" {
		t.Errorf("existing secrets were rotated: %v", vars)
	}
	if len(vars["ALFHEIM_INTERNAL_TOKEN"]) != 64 {
		t.Errorf("ALFHEIM_INTERNAL_TOKEN = %q, want a generated 64 character value", vars["ALFHEIM_INTERNAL_TOKEN"])
	}
	if vars["HOUSEHOLD_POSTGRES_PASSWORD"] == "" {
		t.Error("HOUSEHOLD_POSTGRES_PASSWORD was not generated")
	}
	if len(vars["CHAT_ATTACHMENT_URL_SECRET"]) != 64 {
		t.Errorf("CHAT_ATTACHMENT_URL_SECRET = %q, want a backfilled 64 character value", vars["CHAT_ATTACHMENT_URL_SECRET"])
	}
	if !strings.Contains(stdout.String(), "ALFHEIM_INTERNAL_TOKEN") {
		t.Errorf("stdout = %q, want the generated keys listed", stdout.String())
	}
	// The .env predates the bootstrap PAT expiry; a wiped database would make
	// Zitadel run first-instance init again, so the re-run adds one a week
	// after the test clock's now.
	if vars[bootstrapPATExpiryKey] != "2026-03-08T00:00:00Z" {
		t.Errorf("%s = %q, want one week after now", bootstrapPATExpiryKey, vars[bootstrapPATExpiryKey])
	}

	calls := rec.CallStrings()
	compose := "docker compose -f " + filepath.Join(root, "compose.prod.yaml")
	ensure := indexOfString(calls, compose+ensureDatabasesSuffix)
	stack := indexOfString(calls, compose+" up -d")
	if ensure < 0 || stack < 0 || ensure > stack {
		t.Fatalf("the database init script must run before the stack starts; calls = %v", calls)
	}

	// A second update finds nothing missing and keeps the generated values.
	token := vars["ALFHEIM_INTERNAL_TOKEN"]
	app2, stdout2, _ := newTestApp(t, &Options{InstallDir: root}, healthyDocker(), nil)
	if code := app2.Run(context.Background()); code != ExitOK {
		t.Fatalf("second run exit code = %d", code)
	}
	again, err := envfile.ParseFile(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if again["CHAT_ATTACHMENT_URL_SECRET"] != vars["CHAT_ATTACHMENT_URL_SECRET"] {
		t.Error("a second update must not regenerate CHAT_ATTACHMENT_URL_SECRET")
	}
	if again["ALFHEIM_INTERNAL_TOKEN"] != token {
		t.Error("a second update must not regenerate ALFHEIM_INTERNAL_TOKEN")
	}
	if strings.Contains(stdout2.String(), "new secret") {
		t.Errorf("second run generated secrets again: %s", stdout2.String())
	}
}

func TestUpdateFailsWhenDatabasesCannotBeEnsured(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("DOMAIN=old.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".alfheim.installed"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := healthyDocker()
	compose := "docker compose -f " + filepath.Join(root, "compose.prod.yaml")
	rec.ScriptResult(compose+ensureDatabasesSuffix, runner.Result{ExitCode: 1, Stderr: "psql: error"})
	app, _, stderr := newTestApp(t, &Options{InstallDir: root}, rec, nil)
	if code := app.Run(context.Background()); code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr.String(), "ensure service databases") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestReconfigureOfAnInstallEnsuresDatabases(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".alfheim.installed"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := &Options{
		Reconfigure: true, NonInteractive: true, InstallDir: root,
		Domain: "example.com", TLSStrategy: "internal", AdminEmail: "ops@example.com",
	}
	rec := healthyDocker()
	app, stdout, _ := newTestApp(t, opts, rec, nil)
	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d; stdout=%s", code, stdout.String())
	}
	compose := "docker compose -f " + filepath.Join(root, "compose.prod.yaml")
	if !containsString(rec.CallStrings(), compose+ensureDatabasesSuffix) {
		t.Errorf("a reconfigure must ensure the service databases; calls = %v", rec.CallStrings())
	}
}

func TestRunInteractiveUsesTheWizard(t *testing.T) {
	root := t.TempDir()
	wiz := &stubWizard{
		on: onboarding.Config{
			Preset: onboarding.PresetCustom, BaseDomain: "wizard.example.com",
			AdminEmail: "ops@example.com",
		},
		tls: tls.Config{Strategy: tls.StrategyInternal},
	}
	prov := &stubProvisioner{}
	app, stdout, _ := newTestApp(t, &Options{InstallDir: root}, healthyDocker(), wiz)
	app.Provisioner = prov

	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d; stdout=%s", code, stdout.String())
	}
	if prov.calls == 0 {
		t.Error("the interactive run must provision Zitadel between the two phases")
	}

	vars, err := envfile.ParseFile(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if vars["DOMAIN"] != "wizard.example.com" {
		t.Errorf("DOMAIN = %q, want the wizard answer", vars["DOMAIN"])
	}
}

// TestRunInteractiveSecureMatchesChosenTLSStrategy guards two real bugs. The
// wizard must derive Secure from the TLS strategy exactly like the headless
// path, never from whichever domain preset was applied last (the LAN preset
// once left a mismatched scheme behind). And --tls internal must be HTTPS:
// over plain http:// on a real hostname browsers disable crypto.subtle, so
// every frontend's PKCE login crashed on a fresh internal install.
func TestRunInteractiveSecureMatchesChosenTLSStrategy(t *testing.T) {
	for _, preset := range []onboarding.PresetID{onboarding.PresetCustom, onboarding.PresetLocalhost} {
		for _, s := range tls.Strategies {
			t.Run(string(preset)+"/"+string(s.ID), func(t *testing.T) {
				root := t.TempDir()
				tlsCfg := tls.Config{Strategy: s.ID, APIToken: "tok"}
				if s.ID == tls.StrategyCustomCerts {
					writeCustomCerts(t, root)
				}
				wiz := &stubWizard{
					on: onboarding.Config{
						Preset: preset, BaseDomain: "wizard.example.com",
						AppHost: "alfheim.wizard.example.com", AdminEmail: "ops@example.com",
					},
					tls: tlsCfg,
				}
				app, stdout, stderr := newTestApp(t, &Options{InstallDir: root}, healthyDocker(), wiz)

				if code := app.Run(context.Background()); code != ExitOK {
					t.Fatalf("exit code = %d; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
				}

				vars, err := envfile.ParseFile(filepath.Join(root, ".env"))
				if err != nil {
					t.Fatal(err)
				}
				if vars["ZITADEL_EXTERNALSECURE"] != "true" || vars["ZITADEL_EXTERNALPORT"] != "443" {
					t.Errorf("ZITADEL_EXTERNALSECURE = %q, ZITADEL_EXTERNALPORT = %q, want true/443",
						vars["ZITADEL_EXTERNALSECURE"], vars["ZITADEL_EXTERNALPORT"])
				}
				for _, key := range []string{"ALFHEIM_BASE_URL", "OIDC_ISSUER_URL"} {
					if got := vars[key]; !strings.HasPrefix(got, "https://") {
						t.Errorf("%s = %q, want an HTTPS URL", key, got)
					}
				}

				// The headless path must derive the identical scheme.
				headless := &Options{
					Domain: "wizard.example.com", TLSStrategy: string(s.ID),
					AdminEmail: "ops@example.com", APIToken: "tok",
				}
				on, _, err := headless.HeadlessConfig()
				if err != nil {
					t.Fatal(err)
				}
				if on.Secure != (vars["ZITADEL_EXTERNALSECURE"] == "true") {
					t.Errorf("headless Secure = %t disagrees with the wizard's .env", on.Secure)
				}
			})
		}
	}
}

// writeCustomCerts places PEM-looking files where the custom strategy's
// default certificate mode expects them.
func writeCustomCerts(t *testing.T, root string) {
	t.Helper()
	dir := paths.Layout{Root: root}.DefaultCertDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{tls.ChainFileName, tls.KeyFileName} {
		if err := os.WriteFile(filepath.Join(dir, name),
			[]byte("-----BEGIN X-----\nAA==\n-----END X-----\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRunWizardFailureIsReported(t *testing.T) {
	wiz := &stubWizard{runErr: errors.New("form aborted")}
	app, _, stderr := newTestApp(t, &Options{InstallDir: t.TempDir()}, healthyDocker(), wiz)

	if code := app.Run(context.Background()); code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr.String(), "form aborted") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRunInterruptReturns130(t *testing.T) {
	wiz := &stubWizard{
		on: onboarding.Config{
			Preset: onboarding.PresetCustom, BaseDomain: "example.com",
			AdminEmail: "ops@example.com",
		},
		tls: tls.Config{Strategy: tls.StrategyInternal},
	}
	app, _, stderr := newTestApp(t, &Options{InstallDir: t.TempDir()}, healthyDocker(), wiz)
	// An interrupt arriving during provisioning surfaces the same way as one
	// arriving during a container wait: as a cancelled context.
	app.Provisioner = &stubProvisioner{err: context.Canceled}

	if code := app.Run(context.Background()); code != ExitInterrupt {
		t.Fatalf("exit code = %d, want %d", code, ExitInterrupt)
	}
	if !strings.Contains(stderr.String(), "left running") {
		t.Fatalf("stderr = %q, want reassurance that containers survive", stderr.String())
	}
}

func TestRunRefusesAnUnpreparedHost(t *testing.T) {
	rec := runner.NewRecording(nil)
	rec.StrictLookPath = true // Docker is absent.

	opts := &Options{NonInteractive: true, InstallDir: t.TempDir(),
		Domain: "example.com", TLSStrategy: "internal", AdminEmail: "ops@example.com"}
	app, _, stderr := newTestApp(t, opts, rec, nil)
	// The point of this test: an install must refuse on a host it cannot use.
	app.Inspector = unpreparedHost()

	if code := app.Run(context.Background()); code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr.String(), "not ready") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestDryRunToleratesAnUnpreparedHost(t *testing.T) {
	rec := runner.NewRecording(nil)
	rec.StrictLookPath = true

	opts := &Options{DryRun: true, NonInteractive: true, InstallDir: t.TempDir(),
		Domain: "example.com", TLSStrategy: "internal", AdminEmail: "ops@example.com"}
	app, stdout, stderr := newTestApp(t, opts, rec, nil)
	// The point of this test: a host that cannot run an install must still
	// render configuration during a dry run.
	app.Inspector = unpreparedHost()

	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr=%s", code, ExitOK, stderr.String())
	}
	if !strings.Contains(stderr.String(), "dry run") {
		t.Errorf("stderr = %q, want an explanation", stderr.String())
	}
	if !strings.Contains(stdout.String(), "Dry run complete") {
		t.Errorf("stdout = %q", stdout.String())
	}
}

func TestRunUpdateModeSkipsTheWizard(t *testing.T) {
	root := t.TempDir()
	// An existing installation.
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("DOMAIN=old.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".alfheim.installed"), []byte("version=v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	wiz := &stubWizard{runErr: errors.New("the wizard must not run during an update")}
	rec := healthyDocker()
	app, stdout, _ := newTestApp(t, &Options{InstallDir: root}, rec, wiz)

	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d; stdout=%s", code, stdout.String())
	}
	if !strings.Contains(stdout.String(), "existing installation") {
		t.Errorf("stdout = %q", stdout.String())
	}
	compose := filepath.Join(root, "compose.prod.yaml")
	if !containsString(rec.CallStrings(), "docker compose -f "+compose+" up -d") {
		t.Error("an update must still restart the stack")
	}
}

func TestUpdateModeDryRunStartsNothing(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".alfheim.installed"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := healthyDocker()
	app, stdout, _ := newTestApp(t, &Options{InstallDir: root, DryRun: true}, rec, nil)

	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d", code)
	}
	for _, c := range rec.CallStrings() {
		if strings.Contains(c, "up -d") {
			t.Fatalf("a dry-run update started containers: %s", c)
		}
	}
	if !strings.Contains(stdout.String(), "no container was started") {
		t.Errorf("stdout = %q", stdout.String())
	}
}

func TestReconfigurePreservesExistingSecrets(t *testing.T) {
	root := t.TempDir()
	const masterkey = "0123456789abcdef0123456789abcdef"
	existing := "ZITADEL_MASTERKEY=" + masterkey + "\nPOSTGRES_PASSWORD=keep-me\n"
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	opts := &Options{
		Reconfigure: true, NonInteractive: true, InstallDir: root,
		Domain: "new.example.com", TLSStrategy: "internal", AdminEmail: "ops@example.com",
	}
	app, stdout, _ := newTestApp(t, opts, healthyDocker(), nil)

	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d; stdout=%s", code, stdout.String())
	}

	vars, err := envfile.ParseFile(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	// Rotating the masterkey would make the Zitadel database unreadable.
	if vars["ZITADEL_MASTERKEY"] != masterkey {
		t.Errorf("ZITADEL_MASTERKEY = %q, want it preserved", vars["ZITADEL_MASTERKEY"])
	}
	if vars["POSTGRES_PASSWORD"] != "keep-me" {
		t.Errorf("POSTGRES_PASSWORD = %q, want it preserved", vars["POSTGRES_PASSWORD"])
	}
	// The new domain must have been applied.
	if vars["DOMAIN"] != "new.example.com" {
		t.Errorf("DOMAIN = %q, want the reconfigured value", vars["DOMAIN"])
	}
}

func TestReconfigureCarriesForwardProvisionedCredentials(t *testing.T) {
	root := t.TempDir()
	existing := "ZITADEL_BOOTSTRAP_PAT=old-pat\n" +
		"ZITADEL_PROJECT_ID=proj-123\n" +
		"OIDC_AUDIENCE=proj-123\n" +
		"ALFHEIM_WEB_CLIENT_ID=web-client-1\n" +
		"GRAFANA_OIDC_CLIENT_ID=grafana-client-1\n" +
		"GRAFANA_OIDC_CLIENT_SECRET=grafana-secret-1\n" +
		"ALFHEIM_RATE_LIMIT_LOOKUP=120\n"
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	// A dry run renders into a fresh temp directory and returns before
	// provisioning ever runs, so it isolates exactly the render-time
	// carry-forward this test targets.
	opts := &Options{
		Reconfigure: true, DryRun: true, NonInteractive: true, InstallDir: root,
		Domain: "new.example.com", TLSStrategy: "internal", AdminEmail: "ops@example.com",
	}
	app, stdout, _ := newTestApp(t, opts, healthyDocker(), nil)

	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d; stdout=%s", code, stdout.String())
	}

	target := dryRunTargetFromStdout(t, stdout.String())
	vars, err := envfile.ParseFile(target)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"ZITADEL_BOOTSTRAP_PAT":      "old-pat",
		"ZITADEL_PROJECT_ID":         "proj-123",
		"OIDC_AUDIENCE":              "proj-123",
		"ALFHEIM_WEB_CLIENT_ID":      "web-client-1",
		"GRAFANA_OIDC_CLIENT_ID":     "grafana-client-1",
		"GRAFANA_OIDC_CLIENT_SECRET": "grafana-secret-1",
		"ALFHEIM_RATE_LIMIT_LOOKUP":  "120",
	}
	for key, want := range want {
		if vars[key] != want {
			t.Errorf("%s = %q, want the previous value %q carried forward", key, vars[key], want)
		}
	}
}

func TestRenderConfigurationPlaceholderWhenNoPreviousValue(t *testing.T) {
	root := t.TempDir()
	opts := &Options{
		DryRun: true, NonInteractive: true, InstallDir: root,
		Domain: "example.com", TLSStrategy: "internal", AdminEmail: "ops@example.com",
	}
	app, stdout, _ := newTestApp(t, opts, healthyDocker(), nil)

	if code := app.Run(context.Background()); code != ExitOK {
		t.Fatalf("exit code = %d; stdout=%s", code, stdout.String())
	}

	target := dryRunTargetFromStdout(t, stdout.String())
	vars, err := envfile.ParseFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if vars["ZITADEL_PROJECT_ID"] != "__PROVISIONED__" {
		t.Errorf("ZITADEL_PROJECT_ID = %q, want the template placeholder with no previous install",
			vars["ZITADEL_PROJECT_ID"])
	}
	if vars["ZITADEL_BOOTSTRAP_PAT"] != "" {
		t.Errorf("ZITADEL_BOOTSTRAP_PAT = %q, want empty with no previous install", vars["ZITADEL_BOOTSTRAP_PAT"])
	}
}

// dryRunTargetFromStdout extracts the rendered .env path from the "Wrote
// <path>" line a dry run prints.
func dryRunTargetFromStdout(t *testing.T, out string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Wrote ") && strings.HasSuffix(line, ".env") {
			return strings.TrimPrefix(line, "Wrote ")
		}
	}
	t.Fatalf("no 'Wrote ...env' line found in stdout:\n%s", out)
	return ""
}

func TestCarryForwardOperatorTuned(t *testing.T) {
	got := carryForwardOperatorTuned(map[string]string{
		"ALFHEIM_RATE_LIMIT_LOOKUP":  "120",
		"ALFHEIM_RATE_LIMIT_API":     "",
		"ALFHEIM_HOST":               "alfheim.example.com",
		"ALFHEIM_SIGNUP_ALLOWLIST":   "@family.example",
		"INTEGRATIONS_ALLOWED_HOSTS": "192.168.1.0/24",
	})
	if len(got) != 3 || got["ALFHEIM_RATE_LIMIT_LOOKUP"] != "120" || got["ALFHEIM_SIGNUP_ALLOWLIST"] != "@family.example" ||
		got["INTEGRATIONS_ALLOWED_HOSTS"] != "192.168.1.0/24" {
		t.Fatalf("carryForwardOperatorTuned() = %v, want the rate limit, the sign-up allowlist and the plugin allowlist", got)
	}
}

func TestCarryForwardProvisioned(t *testing.T) {
	got := carryForwardProvisioned(map[string]string{
		"ZITADEL_BOOTSTRAP_PAT": "real-pat",
		"ZITADEL_PROJECT_ID":    "__PROVISIONED__",
		"OIDC_AUDIENCE":         "",
		"ALFHEIM_WEB_CLIENT_ID": "web-1",
	})
	want := map[string]string{
		"ZITADEL_BOOTSTRAP_PAT": "real-pat",
		"ALFHEIM_WEB_CLIENT_ID": "web-1",
	}
	if len(got) != len(want) {
		t.Fatalf("carryForwardProvisioned() = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestRunRejectsAnInvalidInstallDir(t *testing.T) {
	app, _, stderr := newTestApp(t, &Options{InstallDir: ""}, healthyDocker(), nil)
	if code := app.Run(context.Background()); code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr.String(), "install root") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRunHeadlessMissingAnswerIsReported(t *testing.T) {
	opts := &Options{NonInteractive: true, InstallDir: t.TempDir()}
	app, _, stderr := newTestApp(t, opts, healthyDocker(), nil)

	if code := app.Run(context.Background()); code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr.String(), "--domain") {
		t.Fatalf("stderr = %q, want the missing input named", stderr.String())
	}
}

func TestRunCustomCertsWithMissingFilesFails(t *testing.T) {
	root := t.TempDir()
	opts := &Options{
		NonInteractive: true, InstallDir: root,
		Domain: "example.com", TLSStrategy: "custom", AdminEmail: "ops@example.com",
	}
	app, _, stderr := newTestApp(t, opts, healthyDocker(), nil)

	if code := app.Run(context.Background()); code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr.String(), "fullchain.pem") {
		t.Fatalf("stderr = %q, want the expected file names", stderr.String())
	}
}

func TestFirstNonEmpty(t *testing.T) {
	if got := firstNonEmpty("", "", "c"); got != "c" {
		t.Errorf("firstNonEmpty() = %q", got)
	}
	if got := firstNonEmpty(); got != "" {
		t.Errorf("firstNonEmpty() = %q, want empty", got)
	}
}

func TestJoinLines(t *testing.T) {
	if got := joinLines([]string{"a", "b"}); got != "a\n  - b" {
		t.Errorf("joinLines() = %q", got)
	}
}

func containsString(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}
