package preflight

import (
	"context"
	"errors"
	"strings"
	"testing"

	"alfheim/installer/internal/shared/runner"
)

// testCompose is a project whose env file is still in the staging directory.
func testCompose(r runner.Runner, profiles ...string) Compose {
	return Compose{Runner: r, Root: "/srv/alfheim", File: "/srv/alfheim/compose.prod.yaml",
		EnvFile: "/tmp/stage/.env", Profiles: profiles}
}

const composePrefix = "docker compose --project-directory /srv/alfheim --env-file /tmp/stage/.env " +
	"-f /srv/alfheim/compose.prod.yaml "

func TestComposeConfigCheckPassesACleanConfig(t *testing.T) {
	rec := runner.NewRecording(nil)
	if err := (ComposeConfigCheck{Compose: testCompose(rec, "chores")}).Run(context.Background()); err != nil {
		t.Fatalf("err = %v", err)
	}
	calls := rec.Calls()
	if len(calls) != 1 || calls[0].String() != composePrefix+"config -q" {
		t.Fatalf("calls = %v", rec.CallStrings())
	}
	if calls[0].Env[0] != "COMPOSE_PROFILES=chores" || calls[0].Dir != "/srv/alfheim" {
		t.Errorf("command = %+v, want the enabled profiles in the project directory", calls[0])
	}
}

func TestComposeConfigCheckReportsEveryUnsetVariable(t *testing.T) {
	rec := runner.NewRecording(map[string]runner.Result{
		composePrefix + "config -q": {Stderr: `time="x" level=warning msg="The \"S3_PUBLIC_URL\" variable is not set. Defaulting to a blank string."` + "\n" +
			`time="x" level=warning msg="The \"SMTP_HOST\" variable is not set. Defaulting to a blank string."` + "\n" +
			`time="x" level=warning msg="The \"SMTP_HOST\" variable is not set. Defaulting to a blank string."`},
	})
	problems := split(ComposeConfigCheck{Compose: testCompose(rec)}.Run(context.Background()))
	if len(problems) != 2 {
		t.Fatalf("problems = %v, want S3_PUBLIC_URL and SMTP_HOST once each", problems)
	}
	if !strings.Contains(problems[0].Error(), "S3_PUBLIC_URL") || !strings.Contains(problems[1].Error(), "SMTP_HOST") {
		t.Errorf("problems = %v", problems)
	}
}

func TestComposeConfigCheckReportsARejectedFile(t *testing.T) {
	rec := runner.NewRecording(map[string]runner.Result{
		composePrefix + "config -q": {ExitCode: 1, Stderr: "required variable IMAGE_TAG is missing a value"},
	})
	err := ComposeConfigCheck{Compose: testCompose(rec)}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "IMAGE_TAG is missing a value") {
		t.Fatalf("err = %v", err)
	}
}

func TestComposeConfigCheckReportsARunnerError(t *testing.T) {
	rec := runner.NewRecording(nil)
	rec.ScriptError(composePrefix+"config -q", errors.New("exec: docker not found"))
	err := ComposeConfigCheck{Compose: testCompose(rec)}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "docker not found") {
		t.Fatalf("err = %v", err)
	}
}

func TestTailShortensLongOutput(t *testing.T) {
	if got := tail(""); got != "(no output)" {
		t.Errorf("tail(\"\") = %q", got)
	}
	long := strings.Repeat("x", 1000) + "the end"
	if got := tail(long); !strings.HasSuffix(got, "the end") || len(got) > 410 {
		t.Errorf("tail(long) = %d bytes", len(got))
	}
}
