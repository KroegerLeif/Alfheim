package preflight

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"alfheim/installer/internal/shared/runner"
)

// MinFreeBytes is the free space the Docker data root needs for a fresh
// install: every image of the full app set extracts to about 3.6 GB
// (measured in issue #450), plus room for the first volumes and logs.
const MinFreeBytes uint64 = 4 << 30

// DiskSpaceCheck verifies the free space on the Docker data root. A full
// disk otherwise surfaces as a containerd layer-extraction error halfway
// through the image pull.
type DiskSpaceCheck struct {
	Runner runner.Runner
	// MinFree is the required free space in bytes.
	MinFree uint64
	// Free reports the bytes available to unprivileged users on the file
	// system holding path. FreeBytes unless a test replaces it.
	Free func(path string) (uint64, error)
	// Log receives a note when the data root cannot be measured from this
	// host. Nil keeps it quiet.
	Log io.Writer
}

// Name implements Check.
func (DiskSpaceCheck) Name() string { return "disk" }

// Run implements Check.
func (c DiskSpaceCheck) Run(ctx context.Context) error {
	res, err := c.Runner.Run(ctx, runner.Command{
		Name: "docker", Args: []string{"info", "--format", "{{.DockerRootDir}}"},
	})
	if err != nil {
		return fmt.Errorf("find the Docker data root: %w", err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("find the Docker data root with docker info: %s", tail(res.Stderr))
	}
	root := strings.TrimSpace(res.Stdout)

	free := c.Free
	if free == nil {
		free = FreeBytes
	}
	available, err := free(root)
	if errors.Is(err, fs.ErrNotExist) {
		// Docker Desktop and OrbStack keep the data root inside their VM,
		// which has its own disk; it cannot be measured from the host.
		if c.Log != nil {
			fmt.Fprintf(c.Log, "  note: the Docker data root %s is not on this host (Docker Desktop or "+
				"OrbStack VM); make sure its disk has %s free\n", root, gib(c.MinFree))
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("measure free space on %s: %w", root, err)
	}
	if available < c.MinFree {
		return fmt.Errorf("the Docker data root %s has %s free, the images need at least %s; "+
			"free space with: docker system prune", root, gib(available), gib(c.MinFree))
	}
	return nil
}

// gib renders a byte count in GiB with one decimal.
func gib(b uint64) string {
	return fmt.Sprintf("%.1f GiB", float64(b)/(1<<30))
}
