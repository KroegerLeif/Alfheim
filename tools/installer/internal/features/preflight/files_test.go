package preflight

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestRequiredFilesFollowTheProfiles(t *testing.T) {
	root := "/srv/alfheim"
	lean := RequiredFiles(root, nil)
	if len(lean) != 2 {
		t.Fatalf("Lean Core files = %v, want compose.prod.yaml and the postgres init script", lean)
	}
	withTelemetry := RequiredFiles(root, []string{"chores", "telemetry"})
	if len(withTelemetry) != len(boundFiles) {
		t.Fatalf("telemetry files = %v, want all %d", withTelemetry, len(boundFiles))
	}
	if want := filepath.Join(root, "infrastructure", "telemetry", "vector", "vector.toml"); !contains(withTelemetry, want) {
		t.Errorf("telemetry files lack %s", want)
	}
}

func TestFilesCheckReportsEveryProblem(t *testing.T) {
	root := t.TempDir()
	present := filepath.Join(root, "compose.prod.yaml")
	if err := os.WriteFile(present, []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "config.yaml")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(root, "init-multiple-dbs.sh")

	err := FilesCheck{Files: []string{present, dir, missing}}.Run(context.Background())
	problems := split(err)
	if len(problems) != 2 {
		t.Fatalf("problems = %v, want the directory and the missing file", problems)
	}
	if !strings.Contains(problems[0].Error(), "is a directory") || !strings.Contains(problems[1].Error(), "is missing") {
		t.Errorf("problems = %v", problems)
	}
}

func TestFilesCheckReportsUnreadablePaths(t *testing.T) {
	stat := func(string) (fs.FileInfo, error) { return nil, fs.ErrPermission }
	err := FilesCheck{Files: []string{"/x"}, Stat: stat}.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "cannot read /x") {
		t.Fatalf("err = %v", err)
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Error("the stat error is not wrapped")
	}
}

var (
	composeService  = regexp.MustCompile(`^  ([a-z0-9-]+):\s*$`)
	composeProfiles = regexp.MustCompile(`^\s+profiles:\s*\["([a-z0-9-]+)"\]`)
	composeBind     = regexp.MustCompile(`^\s+- \./([^:]+):`)
)

// TestBoundFilesMatchComposeProdYAML keeps boundFiles in step with every
// file (not directory) compose.prod.yaml bind-mounts from the repository.
func TestBoundFilesMatchComposeProdYAML(t *testing.T) {
	repo := filepath.Join("..", "..", "..", "..", "..")
	f, err := os.Open(filepath.Join(repo, "compose.prod.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	// required maps each bound file to its profile; "" wins over a profile,
	// since a Lean Core service then needs it too.
	required := map[string]string{}
	service, profile := "", ""
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if m := composeService.FindStringSubmatch(line); m != nil {
			service, profile = m[1], ""
			continue
		}
		if m := composeProfiles.FindStringSubmatch(line); m != nil && service != "" {
			profile = m[1]
			continue
		}
		m := composeBind.FindStringSubmatch(line)
		if m == nil || m[1] == "infrastructure/caddy/Caddyfile" {
			continue
		}
		info, err := os.Stat(filepath.Join(repo, m[1]))
		if err != nil || info.IsDir() {
			continue
		}
		if p, seen := required[m[1]]; !seen || p != "" {
			required[m[1]] = profile
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(required) == 0 {
		t.Fatal("found no bind-mounted files in compose.prod.yaml; the parser is out of date")
	}

	listed := map[string]string{}
	for _, b := range boundFiles {
		listed[b.Path] = b.Profile
	}
	for path, p := range required {
		got, ok := listed[path]
		if !ok {
			t.Errorf("compose.prod.yaml bind-mounts %s, which boundFiles does not list", path)
		} else if got != p {
			t.Errorf("boundFiles lists %s under profile %q, compose.prod.yaml needs it for %q", path, got, p)
		}
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
