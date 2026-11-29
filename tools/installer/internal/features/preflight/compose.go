package preflight

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"alfheim/installer/internal/shared/runner"
)

// Compose describes the docker compose project the install is about to
// start: the installation root and its compose.prod.yaml, but the .env that
// has not been written there yet, and the profiles of the enabled apps.
type Compose struct {
	Runner runner.Runner
	// Root is the installation root, the compose project directory.
	Root string
	// File is the compose.prod.yaml under Root.
	File string
	// EnvFile is the rendered .env, still outside Root.
	EnvFile string
	// Profiles are the compose profiles that will be started.
	Profiles []string
}

// run executes one docker compose sub-command against the project.
func (c Compose) run(ctx context.Context, args ...string) (runner.Result, error) {
	full := append([]string{
		"compose", "--project-directory", c.Root, "--env-file", c.EnvFile, "-f", c.File,
	}, args...)
	return c.Runner.Run(ctx, runner.Command{
		Name: "docker",
		Args: full,
		Dir:  c.Root,
		// Set even when empty: it overrides COMPOSE_PROFILES from the env
		// file, exactly as the bootstrap does (bootstrap.WithProfiles).
		Env: []string{"COMPOSE_PROFILES=" + strings.Join(c.Profiles, ",")},
	})
}

// unsetVariable matches Compose's warning for a variable that resolves to
// nothing, for example: The "S3_PUBLIC_URL" variable is not set. Defaulting
// to a blank string. Without a terminal Compose logs it as logfmt, where the
// quotes are escaped (msg="The \"S3_PUBLIC_URL\" variable ...").
var unsetVariable = regexp.MustCompile(`\\?"([A-Za-z_][A-Za-z0-9_]*)\\?" variable is not set`)

// ComposeConfigCheck runs `docker compose config -q` against the env about to
// be written and fails on any error or unset-variable warning (issue #442).
type ComposeConfigCheck struct {
	Compose Compose
}

// Name implements Check.
func (ComposeConfigCheck) Name() string { return "compose" }

// Run implements Check.
func (c ComposeConfigCheck) Run(ctx context.Context) error {
	res, err := c.Compose.run(ctx, "config", "-q")
	if err != nil {
		return fmt.Errorf("run docker compose config: %w", err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("docker compose config rejected %s: %s", c.Compose.File, tail(res.Stderr))
	}
	var problems []error
	seen := map[string]bool{}
	for _, m := range unsetVariable.FindAllStringSubmatch(res.Stderr, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		problems = append(problems, fmt.Errorf("variable %s is not set in the rendered .env", m[1]))
	}
	return errors.Join(problems...)
}

// tail keeps the end of command output, where the actual error usually is.
func tail(s string) string {
	s = strings.TrimSpace(s)
	const limit = 400
	if len(s) > limit {
		s = "…" + s[len(s)-limit:]
	}
	if s == "" {
		return "(no output)"
	}
	return s
}
