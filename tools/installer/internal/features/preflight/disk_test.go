package preflight

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"alfheim/installer/internal/features/tls"
	"alfheim/installer/internal/shared/runner"
)

const dataRootKey = "docker info --format {{.DockerRootDir}}"

func dataRoot(path string) *runner.RecordingRunner {
	return runner.NewRecording(map[string]runner.Result{dataRootKey: {Stdout: path + "\n"}})
}

func freeSpace(bytes uint64, err error) func(string) (uint64, error) {
	return func(string) (uint64, error) { return bytes, err }
}

func TestDiskSpaceCheck(t *testing.T) {
	enough := DiskSpaceCheck{Runner: dataRoot("/var/lib/docker"), MinFree: 4 << 30, Free: freeSpace(10<<30, nil)}
	if err := enough.Run(context.Background()); err != nil {
		t.Errorf("10 GiB free: err = %v", err)
	}

	short := DiskSpaceCheck{Runner: dataRoot("/var/lib/docker"), MinFree: 4 << 30, Free: freeSpace(1<<30, nil)}
	err := short.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "/var/lib/docker has 1.0 GiB free, the images need at least 4.0 GiB") {
		t.Errorf("1 GiB free: err = %v", err)
	}

	broken := DiskSpaceCheck{Runner: dataRoot("/var/lib/docker"), Free: freeSpace(0, fs.ErrPermission)}
	if err := broken.Run(context.Background()); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("statfs error: err = %v", err)
	}
}

func TestDiskSpaceCheckNotesADataRootInsideAVM(t *testing.T) {
	var log bytes.Buffer
	vm := DiskSpaceCheck{Runner: dataRoot("/var/lib/docker"), MinFree: 4 << 30, Log: &log,
		Free: freeSpace(0, fmt.Errorf("statfs: %w", fs.ErrNotExist))}
	if err := vm.Run(context.Background()); err != nil {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(log.String(), "not on this host") {
		t.Errorf("log = %q", log.String())
	}
}

func TestDiskSpaceCheckReportsDockerInfoFailures(t *testing.T) {
	failing := runner.NewRecording(map[string]runner.Result{dataRootKey: {ExitCode: 1, Stderr: "Cannot connect"}})
	if err := (DiskSpaceCheck{Runner: failing}).Run(context.Background()); err == nil || !strings.Contains(err.Error(), "Cannot connect") {
		t.Errorf("err = %v", err)
	}
	broken := runner.NewRecording(nil)
	broken.ScriptError(dataRootKey, errors.New("exec failed"))
	if err := (DiskSpaceCheck{Runner: broken}).Run(context.Background()); err == nil {
		t.Error("a runner error passed")
	}
}

func TestFreeBytesMeasuresARealDirectory(t *testing.T) {
	if free, err := FreeBytes(t.TempDir()); err != nil || free == 0 {
		t.Fatalf("FreeBytes = %d, %v", free, err)
	}
	if _, err := FreeBytes("/does/not/exist/alfheim"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}

// stubDNS answers like tls.DNSPreflight without calling a DNS API.
type stubDNS struct {
	warnings []string
	err      error
	hosts    []string
}

func (s *stubDNS) Check(_ context.Context, _ tls.Config, hosts []string) ([]string, error) {
	s.hosts = hosts
	return s.warnings, s.err
}

func TestDNSCheckForwardsWarningsAndErrors(t *testing.T) {
	var warn bytes.Buffer
	dns := &stubDNS{warnings: []string{"leftover TXT"}, err: errors.New("token rejected")}
	check := DNSCheck{Preflight: dns, Hosts: []string{"auth.example.com"}, Warn: &warn}

	if err := check.Run(context.Background()); err == nil || err.Error() != "token rejected" {
		t.Fatalf("err = %v", err)
	}
	if warn.String() != "Warning: leftover TXT\n" || dns.hosts[0] != "auth.example.com" {
		t.Errorf("warn = %q, hosts = %v", warn.String(), dns.hosts)
	}
	if check.Name() != "dns" {
		t.Errorf("name = %q", check.Name())
	}
}
