package provisioning

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestBuildInput_NativeApp(t *testing.T) {
	in := BuildInput("Alfheim", "https://alfheim.example.com", true, AppSlugs)
	want := AppSpec{
		Name: NativeAppName, Type: AppTypeNative, DevMode: true,
		RedirectURIs: []string{NativeRedirectURI}, PostLogoutRedirectURIs: []string{NativeLogoutRedirectURI},
	}
	if !reflect.DeepEqual(in.NativeApp, want) {
		t.Errorf("NativeApp = %+v, want %+v", in.NativeApp, want)
	}
	if in.Tokens != DefaultTokenLifetimes {
		t.Errorf("Tokens = %+v", in.Tokens)
	}
}

func TestProvision_NativeAppAndLifetimesAreIdempotent(t *testing.T) {
	c := newFakeClient()
	first, err := Provision(context.Background(), c, testInput(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.NativeClientID != "client-"+NativeAppName {
		t.Fatalf("NativeClientID = %q", first.NativeClientID)
	}
	if got := first.EnvUpdates()[NativeClientIDEnvKey]; got != first.NativeClientID {
		t.Errorf("EnvUpdates[%s] = %q", NativeClientIDEnvKey, got)
	}
	if c.tokens != DefaultTokenLifetimes {
		t.Errorf("token lifetimes = %+v", c.tokens)
	}
	second, err := Provision(context.Background(), c, testInput(), first.EnvUpdates())
	if err != nil {
		t.Fatal(err)
	}
	if second.NativeClientID != first.NativeClientID || len(second.Warnings) != 0 {
		t.Errorf("second run = %+v", second)
	}
}

func TestProvision_SkipsNativeAppAndLifetimesWhenUnset(t *testing.T) {
	c := newFakeClient()
	in := testInput()
	in.NativeApp, in.Tokens = AppSpec{}, TokenLifetimes{}
	res, err := Provision(context.Background(), c, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.NativeClientID != "" || strings.Contains(strings.Join(c.calls, ","), "EnsureTokenLifetimes") {
		t.Errorf("result = %+v, calls = %v", res, c.calls)
	}
	if _, ok := res.EnvUpdates()[NativeClientIDEnvKey]; ok {
		t.Error("an empty native client id must not be written to .env")
	}
}

func TestProvision_NativeAndLifetimeFailures(t *testing.T) {
	existing := map[string]string{"ALFHEIM_WEB_CLIENT_ID": "client-Alfheim Web"}
	boom := errors.New("boom")
	for name, setup := range map[string]func(*fakeClient){
		"native app": func(c *fakeClient) { c.appErr = map[string]error{NativeAppName: boom} },
		"lifetimes":  func(c *fakeClient) { c.tokensErr = boom },
	} {
		c := newFakeClient()
		setup(c)
		if _, err := Provision(context.Background(), c, testInput(), nil); err == nil {
			t.Errorf("%s: a fresh install must fail", name)
		}
		c = newFakeClient()
		setup(c)
		res, err := Provision(context.Background(), c, testInput(), existing)
		if err != nil || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "boom") {
			t.Errorf("%s: existing install = %+v, %v; want one warning", name, res.Warnings, err)
		}
	}
}

func TestHTTPClient_EnsureOIDCApp_NativeClient(t *testing.T) {
	routes := map[string]rpcReply{
		applicationService + "ListApplications": ok(map[string]any{}),
		applicationService + "CreateApplication": func(body map[string]any) (int, any) {
			cfg, _ := body["oidcConfiguration"].(map[string]any)
			if cfg["applicationType"] != "OIDC_APP_TYPE_NATIVE" || cfg["authMethodType"] != "OIDC_AUTH_METHOD_TYPE_NONE" {
				t.Errorf("oidcConfiguration = %v, want a public native client", cfg)
			}
			return 200, map[string]any{"oidcConfiguration": map[string]any{"clientId": "native-client"}}
		},
	}
	c, _ := newTestClient(t, v2Fake(t, routes, nil))
	creds, err := c.EnsureOIDCApp(context.Background(), "proj-1", NativeAppSpec(false))
	if err != nil || creds.ClientID != "native-client" || creds.ClientSecret != "" {
		t.Fatalf("creds = %+v, err = %v", creds, err)
	}

	// An existing native app is reconciled and never gets a secret.
	var seen []string
	routes = map[string]rpcReply{
		applicationService + "ListApplications":  appList(NativeAppName, "native-client"),
		applicationService + "UpdateApplication": ok(map[string]any{}),
	}
	c, _ = newTestClient(t, v2Fake(t, routes, &seen))
	creds, err = c.EnsureOIDCApp(context.Background(), "proj-1", NativeAppSpec(false))
	if err != nil || creds.ClientID != "native-client" || strings.Contains(strings.Join(seen, ","), "GenerateClientSecret") {
		t.Fatalf("creds = %+v, err = %v, calls = %v", creds, err, seen)
	}
}

// oidcSettingsFake serves the Admin API OIDC settings and records PUT bodies.
func oidcSettingsFake(t *testing.T, current map[string]string, getStatus int, puts *[]map[string]any) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != oidcSettingsPath {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			return
		}
		if r.Method == http.MethodGet {
			if getStatus != http.StatusOK {
				writeJSON(w, getStatus, map[string]any{})
				return
			}
			if current == nil {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte("not json"))
				return
			}
			// Real Zitadel answers with a nested "details" object next to the lifetimes.
			settings := map[string]any{"details": map[string]any{"sequence": "7", "resourceOwner": "inst-1"}}
			for key, value := range current {
				settings[key] = value
			}
			writeJSON(w, http.StatusOK, map[string]any{"settings": settings})
			return
		}
		body := map[string]any{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("PUT body is not JSON: %v", err)
		}
		*puts = append(*puts, body)
		writeJSON(w, http.StatusOK, map[string]any{})
	}
}

func TestHTTPClient_EnsureTokenLifetimes(t *testing.T) {
	want := map[string]string{
		"accessTokenLifetime": "3600s", "idTokenLifetime": "3600s",
		"refreshTokenIdleExpiration": "2592000s", "refreshTokenExpiration": "7776000s",
	}
	var puts []map[string]any
	c, _ := newTestClient(t, oidcSettingsFake(t, map[string]string{"accessTokenLifetime": "43200s"}, http.StatusOK, &puts))
	if err := c.EnsureTokenLifetimes(context.Background(), DefaultTokenLifetimes); err != nil {
		t.Fatal(err)
	}
	if len(puts) != 1 || puts[0]["refreshTokenExpiration"] != "7776000s" || puts[0]["accessTokenLifetime"] != "3600s" {
		t.Fatalf("PUT bodies = %v", puts)
	}

	puts = nil
	c, _ = newTestClient(t, oidcSettingsFake(t, want, http.StatusOK, &puts))
	if err := c.EnsureTokenLifetimes(context.Background(), DefaultTokenLifetimes); err != nil || len(puts) != 0 {
		t.Fatalf("unchanged settings must not be written: err = %v, puts = %v", err, puts)
	}

	for name, h := range map[string]http.HandlerFunc{
		"read fails": oidcSettingsFake(t, want, http.StatusForbidden, &puts),
		"not json":   oidcSettingsFake(t, nil, http.StatusOK, &puts),
		"write fails": func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				writeJSON(w, http.StatusOK, map[string]any{"settings": map[string]string{}})
				return
			}
			writeJSON(w, http.StatusForbidden, map[string]any{})
		},
	} {
		c, _ := newTestClient(t, h)
		if err := c.EnsureTokenLifetimes(context.Background(), DefaultTokenLifetimes); err == nil {
			t.Errorf("%s: error = nil", name)
		}
	}
}

func TestWarningsNameTheCause(t *testing.T) {
	for _, msg := range []string{NativeAppWarning(errors.New("x1")), TokenLifetimesWarning(errors.New("x1"))} {
		if !strings.Contains(msg, "x1") {
			t.Errorf("warning %q does not name its cause", msg)
		}
	}
}
