package preflight

import (
	"context"
	"errors"
	"strings"
	"testing"

	"alfheim/installer/internal/shared/runner"
)

const (
	multiArch = `[{"Ref":"a","Descriptor":{"platform":{"architecture":"amd64","os":"linux"}}},
		{"Ref":"a","Descriptor":{"platform":{"architecture":"arm64","os":"linux"}}},
		{"Ref":"a","Descriptor":{"platform":{"architecture":"unknown","os":"unknown"}}}]`
	amd64Only = `{"Ref":"b","Descriptor":{"platform":{"architecture":"amd64","os":"linux"}}}`
)

func inspectLocal(image string) string {
	return "docker image inspect --format {{.Os}}/{{.Architecture}} " + image
}

func manifestKey(image string) string { return "docker manifest inspect -v " + image }

func TestImageManifestCheckReportsEveryImageWithoutTheHostPlatform(t *testing.T) {
	rec := runner.NewRecording(map[string]runner.Result{
		composePrefix + "config --images": {Stdout: "ghcr.io/x/multi:v1\nghcr.io/x/amd:v1\nghcr.io/x/gone:v1\n" +
			"ghcr.io/x/local:v1\nghcr.io/x/multi:v1\n"},
		inspectLocal("ghcr.io/x/multi:v1"): {ExitCode: 1},
		inspectLocal("ghcr.io/x/amd:v1"):   {ExitCode: 1},
		inspectLocal("ghcr.io/x/gone:v1"):  {ExitCode: 1},
		inspectLocal("ghcr.io/x/local:v1"): {Stdout: "linux/arm64\n"},
		manifestKey("ghcr.io/x/multi:v1"):  {Stdout: multiArch},
		manifestKey("ghcr.io/x/amd:v1"):    {Stdout: amd64Only},
		manifestKey("ghcr.io/x/gone:v1"):   {ExitCode: 1, Stderr: "no such manifest: ghcr.io/x/gone:v1"},
	})
	check := ImageManifestCheck{Compose: testCompose(rec, "telemetry"), Platform: "linux/arm64"}

	problems := split(check.Run(context.Background()))
	if len(problems) != 2 {
		t.Fatalf("problems = %v, want amd (wrong platform) and gone (missing)", problems)
	}
	joined := problems[0].Error() + "\n" + problems[1].Error()
	for _, want := range []string{"ghcr.io/x/amd:v1 has no linux/arm64 image (available: linux/amd64)", "no such manifest"} {
		if !strings.Contains(joined, want) {
			t.Errorf("problems %q lack %q", joined, want)
		}
	}
	for _, c := range rec.CallStrings() {
		if c == manifestKey("ghcr.io/x/local:v1") {
			t.Error("an image already present locally was looked up in the registry")
		}
	}
}

func TestImageManifestCheckReportsAFailedImageList(t *testing.T) {
	rec := runner.NewRecording(map[string]runner.Result{
		composePrefix + "config --images": {ExitCode: 1, Stderr: "invalid compose file"},
	})
	err := ImageManifestCheck{Compose: testCompose(rec), Platform: "linux/amd64"}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "invalid compose file") {
		t.Fatalf("err = %v", err)
	}
}

func TestImageManifestCheckReportsRunnerErrors(t *testing.T) {
	rec := runner.NewRecording(map[string]runner.Result{
		composePrefix + "config --images": {Stdout: "a:1\nb:1\n"},
		inspectLocal("b:1"):               {ExitCode: 1},
	})
	rec.ScriptError(inspectLocal("a:1"), errors.New("daemon gone"))
	rec.ScriptError(manifestKey("b:1"), errors.New("network down"))
	problems := split(ImageManifestCheck{Compose: testCompose(rec), Platform: "linux/amd64"}.Run(context.Background()))
	if len(problems) != 2 {
		t.Fatalf("problems = %v", problems)
	}

	rec = runner.NewRecording(nil)
	rec.ScriptError(composePrefix+"config --images", errors.New("no docker"))
	if err := (ImageManifestCheck{Compose: testCompose(rec)}).Run(context.Background()); err == nil {
		t.Fatal("a failed image listing passed")
	}
}

func TestImageManifestCheckReportsAnUnreadableManifest(t *testing.T) {
	rec := runner.NewRecording(map[string]runner.Result{
		composePrefix + "config --images": {Stdout: "a:1\n"},
		inspectLocal("a:1"):               {ExitCode: 1},
		manifestKey("a:1"):                {Stdout: "not json"},
	})
	err := ImageManifestCheck{Compose: testCompose(rec), Platform: "linux/amd64"}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "read the manifest of a:1") {
		t.Fatalf("err = %v", err)
	}
}

func TestManifestPlatformsRejectsABrokenList(t *testing.T) {
	if _, err := manifestPlatforms("[not json"); err == nil {
		t.Fatal("a broken manifest list parsed")
	}
}
