package recovery

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFreshInstallResetRemovesTheStackAndEveryFile(t *testing.T) {
	root := t.TempDir()
	pat := filepath.Join(root, "infrastructure", "zitadel", "machinekey", "pat.txt")
	if err := os.MkdirAll(filepath.Dir(pat), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pat, []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	j := &Journal{Root: root, ComposeFile: filepath.Join(root, "compose.prod.yaml"), Fresh: true}
	j.Wrote(filepath.Join(root, ".env"), false)
	j.Wrote(filepath.Join(root, "infrastructure", "caddy", "Caddyfile"), false)
	j.Watch(pat)
	j.Watch(filepath.Join(root, "infrastructure", "zitadel", "provisioner", "machine-key.json"))

	want := "cd " + root + " && docker compose -f compose.prod.yaml down -v --remove-orphans && " +
		"rm -f -- .env infrastructure/caddy/Caddyfile infrastructure/zitadel/machinekey/pat.txt"
	if got := j.ResetCommand(); got != want {
		t.Fatalf("ResetCommand() =\n  %s\nwant\n  %s", got, want)
	}

	var out bytes.Buffer
	j.Report(&out)
	for _, line := range []string{"  - .env\n", "  - infrastructure/caddy/Caddyfile\n", "  - infrastructure/zitadel/machinekey/pat.txt\n", want} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("report lacks %q:\n%s", line, out.String())
		}
	}
	if strings.Contains(out.String(), "machine-key.json") {
		t.Error("a watched file that does not exist was reported")
	}
}

func TestExistingRootResetRestoresTheBackups(t *testing.T) {
	root := "/srv/my alfheim"
	j := &Journal{
		Root: root, ComposeFile: root + "/compose.prod.yaml",
		BackupDir: root + "/.alfheim-backups/20260301T000000Z",
		Stat:      func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist },
	}
	j.Wrote(root+"/.env", true)
	j.Wrote(root+"/infrastructure/ca/alfheim-root-ca.crt", false)
	// Not fresh: a watched file belongs to the existing installation.
	j.Watch(root + "/infrastructure/zitadel/machinekey/pat.txt")

	want := "cd '/srv/my alfheim' && cp -p .alfheim-backups/20260301T000000Z/.env .env && " +
		"rm -f -- infrastructure/ca/alfheim-root-ca.crt"
	if got := j.ResetCommand(); got != want {
		t.Fatalf("ResetCommand() =\n  %s\nwant\n  %s", got, want)
	}
	var out bytes.Buffer
	j.Report(&out)
	if !strings.Contains(out.String(), "restore the configuration from before this run") {
		t.Errorf("report = %s", out.String())
	}
}

func TestNothingWrittenReportsNothing(t *testing.T) {
	j := &Journal{Root: "/srv", Fresh: true}
	var out bytes.Buffer
	j.Report(&out)
	if out.Len() != 0 || j.ResetCommand() != "" {
		t.Fatalf("report = %q", out.String())
	}
}

func TestQuoteAndRel(t *testing.T) {
	for in, want := range map[string]string{
		"plain/path.txt": "plain/path.txt",
		"it's":           `'it'\''s'`,
		"":               "''",
	} {
		if got := quote(in); got != want {
			t.Errorf("quote(%q) = %q, want %q", in, got, want)
		}
	}
	j := &Journal{Root: "/srv/alfheim"}
	if got := j.rel("/elsewhere/data"); got != "/elsewhere/data" {
		t.Errorf("rel outside the root = %q", got)
	}
}
