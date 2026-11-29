package templating

import (
	"bufio"
	"bytes"
	"regexp"
	"strings"
	"testing"

	"alfheim/installer/internal/features/onboarding"
	"alfheim/installer/internal/features/tls"
)

// envReference matches a ${NAME} or $NAME interpolation. Compose also accepts
// ${NAME:-default} and friends, so only the name part is captured.
var envReference = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)`)

// forwardReferences returns every "KEY -> NAME" pair where the value of KEY
// interpolates NAME before the file assigns it. Docker Compose resolves a
// dotenv file top to bottom, so such a reference silently becomes the empty
// string (issue #442: S3_PUBLIC_URL referenced ALFHEIM_BASE_URL 66 lines
// before it was assigned). Single-quoted values are literal and skipped.
func forwardReferences(env []byte) []string {
	assigned := map[string]bool{}
	var problems []string
	scanner := bufio.NewScanner(bytes.NewReader(env))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		if !ok {
			continue
		}
		if !strings.HasPrefix(value, "'") {
			for _, m := range envReference.FindAllStringSubmatch(value, -1) {
				if !assigned[m[1]] {
					problems = append(problems, key+" -> "+m[1])
				}
			}
		}
		assigned[key] = true
	}
	return problems
}

func TestForwardReferencesDetectsTheIssue442Ordering(t *testing.T) {
	broken := []byte("S3_PUBLIC_URL=${ALFHEIM_BASE_URL}/storage\nALFHEIM_BASE_URL=https://example.com\n")
	if got := forwardReferences(broken); len(got) != 1 || got[0] != "S3_PUBLIC_URL -> ALFHEIM_BASE_URL" {
		t.Fatalf("forwardReferences = %v, want the S3_PUBLIC_URL reference", got)
	}
	fixed := []byte("ALFHEIM_BASE_URL=https://example.com\nS3_PUBLIC_URL=${ALFHEIM_BASE_URL}/storage\n" +
		"LITERAL='${NOT_A_REFERENCE}'\n")
	if got := forwardReferences(fixed); len(got) != 0 {
		t.Fatalf("forwardReferences = %v, want none", got)
	}
}

// TestRenderedEnvAssignsEveryVariableBeforeUse renders env.tmpl for every
// TLS strategy and asserts no value interpolates a variable assigned later.
func TestRenderedEnvAssignsEveryVariableBeforeUse(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	for _, strategy := range []tls.Strategy{tls.StrategyInternal, tls.StrategyHetznerDNS, tls.StrategyDesecDNS} {
		cfg := tls.Config{Strategy: strategy, APIToken: "token", ACMEEmail: "ops@example.com"}
		m := model(t, onboarding.PresetCustom, NewManagerFor(t, cfg))
		env, err := r.RenderEnv(m)
		if err != nil {
			t.Fatalf("%s: %v", strategy, err)
		}
		if problems := forwardReferences(env); len(problems) > 0 {
			t.Errorf("%s: env.tmpl references variables before assigning them: %v", strategy, problems)
		}
	}
}
