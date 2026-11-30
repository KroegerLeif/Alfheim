package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"alfheim/installer/internal/shared/envfile"
	"alfheim/installer/internal/shared/paths"
)

// loginPolicyStub fakes the instance login policy endpoint, which starts out
// with self-registration enabled like a fresh Zitadel, and the organisation
// policy that inherits it.
type loginPolicyStub struct {
	// creds answers the machine key rotation every run starts with.
	creds        *credentialStub
	mu           sync.Mutex
	registerOpen bool
	puts         int
	// mail fakes the e-mail provider endpoints, see smtp_test.go.
	mail emailStub
}

func newLoginPolicyStub() *loginPolicyStub {
	return &loginPolicyStub{creds: newCredentialStub(), registerOpen: true}
}

// handle answers a login policy request and reports whether it did.
func (l *loginPolicyStub) handle(w http.ResponseWriter, r *http.Request) bool {
	if l.creds.handle(w, r) {
		return true
	}
	if handleOperatorAccess(w, r) {
		return true
	}
	if l.handleEmail(w, r) {
		return true
	}
	if r.URL.Path != "/admin/v1/policies/login" && r.URL.Path != "/management/v1/policies/login" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPut && r.URL.Path == "/admin/v1/policies/login" {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		l.registerOpen, _ = body["allowRegister"].(bool)
		l.mail.resetHidden, _ = body["hidePasswordReset"].(bool)
		l.puts++
		_ = json.NewEncoder(w).Encode(map[string]any{})
		return true
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"policy": map[string]any{
		"allowRegister": l.registerOpen, "isDefault": true, "hidePasswordReset": l.mail.resetHidden,
	}})
	return true
}

// handleOperatorAccess answers the project role and grant calls that
// provisioning makes for the Grafana operator role, with a project that has
// role assertion on and a user that already holds the role. It also answers
// the calls that create the alfheim-integrations machine user (#958).
func handleOperatorAccess(w http.ResponseWriter, r *http.Request) bool {
	var resp map[string]any
	switch {
	case r.URL.Path == "/zitadel.project.v2.ProjectService/GetProject":
		resp = map[string]any{"project": map[string]any{
			"projectId": "proj-1", "name": "Alfheim", "organizationId": "org-1", "projectRoleAssertion": true,
		}}
	case r.URL.Path == "/zitadel.project.v2.ProjectService/ListProjectRoles":
		resp = map[string]any{"projectRoles": []map[string]any{{"key": "alfheim_operator"}}}
	case r.URL.Path == "/zitadel.user.v2.UserService/ListUsers":
		resp = map[string]any{"result": []map[string]any{{"userId": "user-1", "username": "admin@example.com"}}}
	case r.URL.Path == "/zitadel.user.v2.UserService/CreateUser":
		resp = map[string]any{"id": "integrations-user"}
	case r.URL.Path == "/management/v1/users/integrations-user/machine":
		resp = map[string]any{}
	case r.URL.Path == "/zitadel.user.v2.UserService/AddSecret":
		resp = map[string]any{"clientSecret": "integrations-secret"}
	case r.URL.Path == "/zitadel.authorization.v2.AuthorizationService/ListAuthorizations":
		resp = map[string]any{"authorizations": []map[string]any{{
			"id": "grant-1", "user": map[string]any{"id": "user-1"}, "project": map[string]any{"id": "proj-1"},
			"roles": []map[string]any{{"key": "alfheim_operator"}},
		}}}
	default:
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
	return true
}

func (l *loginPolicyStub) registrationOpen() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.registerOpen
}

// zitadelStub answers just enough of the Zitadel v2 APIs for RunProvision to
// reconcile a project and two OIDC applications from scratch.
func zitadelStub(t *testing.T, policy *loginPolicyStub) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if policy.handle(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/zitadel.project.v2.ProjectService/ListProjects":
			_ = json.NewEncoder(w).Encode(map[string]any{"projects": []any{}})
		case r.URL.Path == "/zitadel.project.v2.ProjectService/CreateProject":
			_ = json.NewEncoder(w).Encode(map[string]any{"projectId": "proj-1"})
		case r.URL.Path == "/zitadel.application.v2.ApplicationService/ListApplications":
			_ = json.NewEncoder(w).Encode(map[string]any{"applications": []any{}})
		case r.URL.Path == "/zitadel.application.v2.ApplicationService/CreateApplication":
			var body struct {
				OIDC map[string]any `json:"oidcConfiguration"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			cfg := map[string]any{"clientId": "web-client"}
			if body.OIDC["authMethodType"] == "OIDC_AUTH_METHOD_TYPE_BASIC" {
				cfg["clientId"] = "grafana-client"
				cfg["clientSecret"] = "grafana-secret"
			}
			if body.OIDC["applicationType"] == "OIDC_APP_TYPE_NATIVE" {
				cfg["clientId"] = "native-client"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"applicationId": "app-1", "oidcConfiguration": cfg})
		case r.URL.Path == "/admin/v1/settings/oidc":
			// Token lifetimes (#896): report Zitadel's defaults, accept the update.
			_ = json.NewEncoder(w).Encode(map[string]any{"settings": map[string]any{"accessTokenLifetime": "43200s"}})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})
}

// TestRunProvision_Succeeds covers scripts/up.sh's headless path against an
// internal-strategy install: HTTPS to the auth host on the dialled listener,
// trusting the generated root found next to the .env without any flag.
func TestRunProvision_Succeeds(t *testing.T) {
	dir := t.TempDir()
	policy := newLoginPolicyStub()
	addr := startSecureZitadel(t, paths.Layout{Root: dir}, "auth.example.com", zitadelStub(t, policy))

	envPath := writeProvisionEnv(t, dir, "true")
	patPath := filepath.Join(dir, "pat.txt")
	if err := os.WriteFile(patPath, []byte("test-pat\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := RunProvision([]string{
		"--env-file", envPath, "--pat-file", patPath, "--zitadel-tls-addr", addr, "--telemetry",
	}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("RunProvision() = %d, want %d; stderr=%s", code, ExitOK, stderr.String())
	}
	assertProvisionedEnv(t, envPath)
	vars, err := envfile.ParseFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if vars["OTEL_ENABLED"] != "true" {
		t.Errorf("OTEL_ENABLED = %q, want --telemetry to persist true", vars["OTEL_ENABLED"])
	}
	if vars["ALFHEIM_NATIVE_CLIENT_ID"] != "native-client" || !strings.Contains(stdout.String(), "ALFHEIM_NATIVE_CLIENT_ID=native-client") {
		t.Errorf("native client id: .env %q, stdout %q", vars["ALFHEIM_NATIVE_CLIENT_ID"], stdout.String())
	}
	if policy.registrationOpen() {
		t.Error("self-registration is still enabled after RunProvision")
	}
}

// TestRunProvision_LegacyInsecureEnv keeps a plain-HTTP .env provisionable
// through --zitadel-url.
func TestRunProvision_LegacyInsecureEnv(t *testing.T) {
	policy := newLoginPolicyStub()
	srv := httptest.NewServer(zitadelStub(t, policy))
	defer srv.Close()

	dir := t.TempDir()
	envPath := writeProvisionEnv(t, dir, "false")
	// Telemetry already on in .env: no flag is needed to keep Grafana provisioned.
	if err := envfile.Update(envPath, map[string]string{"OTEL_ENABLED": "true"}); err != nil {
		t.Fatal(err)
	}
	patPath := filepath.Join(dir, "pat.txt")
	if err := os.WriteFile(patPath, []byte("test-pat\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := RunProvision([]string{
		"--env-file", envPath, "--pat-file", patPath, "--zitadel-url", srv.URL,
	}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("RunProvision() = %d, want %d; stderr=%s", code, ExitOK, stderr.String())
	}
	assertProvisionedEnv(t, envPath)
	if policy.registrationOpen() {
		t.Error("self-registration is still enabled after RunProvision")
	}
}

// TestRunProvision_TelemetryOff covers the Lean Core default and an explicit
// --telemetry=false: the Grafana client is skipped and an earlier Grafana
// credential in .env survives for a later re-enable.
func TestRunProvision_TelemetryOff(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantOTEL string
	}{
		{"missing OTEL_ENABLED means off", nil, ""},
		{"explicit --telemetry=false", []string{"--telemetry=false"}, "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy := newLoginPolicyStub()
			srv := httptest.NewServer(zitadelStub(t, policy))
			defer srv.Close()

			dir := t.TempDir()
			envPath := writeProvisionEnv(t, dir, "false")
			if err := envfile.Update(envPath, map[string]string{"GRAFANA_OIDC_CLIENT_SECRET": "kept"}); err != nil {
				t.Fatal(err)
			}
			patPath := filepath.Join(dir, "pat.txt")
			if err := os.WriteFile(patPath, []byte("test-pat\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			var stdout, stderr bytes.Buffer
			args := append([]string{"--env-file", envPath, "--pat-file", patPath, "--zitadel-url", srv.URL}, tc.args...)
			if code := RunProvision(args, &stdout, &stderr); code != ExitOK {
				t.Fatalf("RunProvision() = %d, want %d; stderr=%s", code, ExitOK, stderr.String())
			}
			vars, err := envfile.ParseFile(envPath)
			if err != nil {
				t.Fatal(err)
			}
			if vars["GRAFANA_OIDC_CLIENT_SECRET"] != "kept" {
				t.Errorf("GRAFANA_OIDC_CLIENT_SECRET = %q, want the earlier value kept", vars["GRAFANA_OIDC_CLIENT_SECRET"])
			}
			if vars["OTEL_ENABLED"] != tc.wantOTEL {
				t.Errorf("OTEL_ENABLED = %q, want %q", vars["OTEL_ENABLED"], tc.wantOTEL)
			}
			if vars["ALFHEIM_WEB_CLIENT_ID"] != "web-client" {
				t.Errorf("ALFHEIM_WEB_CLIENT_ID = %q", vars["ALFHEIM_WEB_CLIENT_ID"])
			}
			if !strings.Contains(stdout.String(), "Grafana client was skipped") {
				t.Errorf("stdout = %q, want the skip notice", stdout.String())
			}
		})
	}
}

func TestRunProvision_BadCAFile(t *testing.T) {
	dir := t.TempDir()
	envPath := writeProvisionEnv(t, dir, "true")
	patPath := filepath.Join(dir, "pat.txt")
	if err := os.WriteFile(patPath, []byte("test-pat\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := RunProvision([]string{
		"--env-file", envPath, "--pat-file", patPath, "--ca-file", filepath.Join(dir, "nope.crt"),
	}, &stdout, &stderr)
	if code != ExitFailure || !strings.Contains(stderr.String(), "nope.crt") {
		t.Fatalf("RunProvision() = %d, stderr=%s; want a failure naming the CA file", code, stderr.String())
	}
}

func writeProvisionEnv(t *testing.T, dir, secure string) string {
	t.Helper()
	scheme := "https"
	if secure != "true" {
		scheme = "http"
	}
	envPath := filepath.Join(dir, ".env")
	if err := os.WriteFile(envPath, []byte(
		"ZITADEL_EXTERNALDOMAIN=auth.example.com\nALFHEIM_BASE_URL="+scheme+"://alfheim.example.com\n"+
			"ZITADEL_EXTERNALSECURE="+secure+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return envPath
}

func assertProvisionedEnv(t *testing.T, envPath string) {
	t.Helper()
	vars, err := envfile.ParseFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if vars["ZITADEL_PROJECT_ID"] != "proj-1" {
		t.Errorf("ZITADEL_PROJECT_ID = %q", vars["ZITADEL_PROJECT_ID"])
	}
	if vars["OIDC_AUDIENCE"] != "proj-1" {
		t.Errorf("OIDC_AUDIENCE = %q, want the project id", vars["OIDC_AUDIENCE"])
	}
	if vars["GRAFANA_OIDC_CLIENT_SECRET"] != "grafana-secret" {
		t.Errorf("GRAFANA_OIDC_CLIENT_SECRET = %q", vars["GRAFANA_OIDC_CLIENT_SECRET"])
	}
}

func TestRunProvision_RequiresEnvFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := RunProvision([]string{"--pat-file", "/tmp/x"}, &stdout, &stderr)
	if code != ExitUsage {
		t.Fatalf("RunProvision() = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr.String(), "--env-file") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestRunProvision_RejectsUnknownFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := RunProvision([]string{"--nope"}, &stdout, &stderr)
	if code != ExitUsage {
		t.Fatalf("RunProvision() = %d, want %d", code, ExitUsage)
	}
}

func TestRunProvision_RejectsStrayArgument(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := RunProvision([]string{
		"--env-file", "/tmp/x", "--pat-file", "/tmp/y", "extra",
	}, &stdout, &stderr)
	if code != ExitUsage {
		t.Fatalf("RunProvision() = %d, want %d", code, ExitUsage)
	}
}

func TestRunProvision_MissingEnvFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := RunProvision([]string{
		"--env-file", "/does/not/exist", "--pat-file", "/does/not/exist",
	}, &stdout, &stderr)
	if code != ExitFailure {
		t.Fatalf("RunProvision() = %d, want %d", code, ExitFailure)
	}
}

func TestRunProvision_EnvMissingRequiredKeys(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	if err := os.WriteFile(envPath, []byte("FOO=bar\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	patPath := filepath.Join(dir, "pat.txt")
	if err := os.WriteFile(patPath, []byte("pat\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := RunProvision([]string{"--env-file", envPath, "--pat-file", patPath}, &stdout, &stderr)
	if code != ExitFailure {
		t.Fatalf("RunProvision() = %d, want %d; stderr=%s", code, ExitFailure, stderr.String())
	}
	if !strings.Contains(stderr.String(), "ZITADEL_EXTERNALDOMAIN") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestRunProvision_EmptyPATFile(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	if err := os.WriteFile(envPath, []byte(
		"ZITADEL_EXTERNALDOMAIN=auth.example.com\nALFHEIM_BASE_URL=https://alfheim.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	patPath := filepath.Join(dir, "pat.txt")
	if err := os.WriteFile(patPath, []byte("   \n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := RunProvision([]string{"--env-file", envPath, "--pat-file", patPath}, &stdout, &stderr)
	if code != ExitFailure {
		t.Fatalf("RunProvision() = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr.String(), "is empty") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestRunProvision_MissingPATFile(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	if err := os.WriteFile(envPath, []byte(
		"ZITADEL_EXTERNALDOMAIN=auth.example.com\nALFHEIM_BASE_URL=https://alfheim.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := RunProvision([]string{
		"--env-file", envPath, "--pat-file", filepath.Join(dir, "missing.txt"),
	}, &stdout, &stderr)
	if code != ExitFailure {
		t.Fatalf("RunProvision() = %d, want %d", code, ExitFailure)
	}
}
