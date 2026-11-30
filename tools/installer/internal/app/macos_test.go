package app

import (
	"errors"
	"os"
	"testing"

	"alfheim/installer/internal/shared/paths"
)

func TestMachineKeyPreparerOnMacOSOnlyCreatesTheDirectory(t *testing.T) {
	layout := paths.Layout{Root: t.TempDir()}
	p := MachineKeyPreparer{
		OS:      "darwin",
		Geteuid: func() int { return 501 },
		Chown:   func(string, int, int) error { return errors.New("must not chown") },
		Stat:    func(string) (os.FileInfo, error) { return nil, errors.New("must not stat") },
	}
	if err := p.Prepare(layout); err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	if info, err := os.Stat(layout.ZitadelMachineKeyDir()); err != nil || !info.IsDir() {
		t.Fatalf("machinekey dir was not created: %v", err)
	}
	if newMachineKeyPreparer().OS == "" {
		t.Error("the real preparer does not know the host OS")
	}
}

func TestDockerSocketGIDOnMacOSIsTheVMRootGroup(t *testing.T) {
	detect := func() (string, error) { return "998", nil }
	if gid, err := dockerSocketGIDFor("darwin", detect); gid != "0" || err != nil {
		t.Errorf("darwin: gid = %q, %v; want 0", gid, err)
	}
	if gid, err := dockerSocketGIDFor("linux", detect); gid != "998" || err != nil {
		t.Errorf("linux: gid = %q, %v; want the detected group", gid, err)
	}
}
