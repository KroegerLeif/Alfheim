package preflight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"alfheim/installer/internal/shared/runner"
)

// manifestWorkers bounds the parallel registry lookups.
const manifestWorkers = 4

// ImageManifestCheck verifies that every image the enabled services use is
// available for the platform the containers will run on, either already
// pulled or as a manifest in its registry. A missing architecture otherwise
// only surfaces as a failed pull halfway through the install.
type ImageManifestCheck struct {
	Compose Compose
	// Platform is the container platform, for example "linux/arm64".
	Platform string
}

// Name implements Check.
func (ImageManifestCheck) Name() string { return "images" }

// Run implements Check and reports every image without a usable manifest.
func (c ImageManifestCheck) Run(ctx context.Context) error {
	res, err := c.Compose.run(ctx, "config", "--images")
	if err != nil {
		return fmt.Errorf("list images: %w", err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("list images with docker compose config --images: %s", tail(res.Stderr))
	}
	images := uniqueLines(res.Stdout)

	problems := make([]error, len(images))
	var wg sync.WaitGroup
	slots := make(chan struct{}, manifestWorkers)
	for i, image := range images {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			problems[i] = c.checkImage(ctx, image)
		}()
	}
	wg.Wait()
	return errors.Join(problems...)
}

// checkImage accepts a local image of the right platform first, so an
// offline host with preloaded images passes, and asks the registry otherwise.
func (c ImageManifestCheck) checkImage(ctx context.Context, image string) error {
	local, err := c.Compose.Runner.Run(ctx, runner.Command{
		Name: "docker",
		Args: []string{"image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", image},
	})
	if err != nil {
		return fmt.Errorf("inspect %s: %w", image, err)
	}
	if local.ExitCode == 0 && strings.TrimSpace(local.Stdout) == c.Platform {
		return nil
	}

	remote, err := c.Compose.Runner.Run(ctx, runner.Command{
		Name: "docker", Args: []string{"manifest", "inspect", "-v", image},
	})
	if err != nil {
		return fmt.Errorf("look up %s: %w", image, err)
	}
	if remote.ExitCode != 0 {
		return fmt.Errorf("%s cannot be found in its registry: %s", image, tail(remote.Stderr))
	}
	platforms, err := manifestPlatforms(remote.Stdout)
	if err != nil {
		return fmt.Errorf("read the manifest of %s: %w", image, err)
	}
	for _, p := range platforms {
		if p == c.Platform {
			return nil
		}
	}
	return fmt.Errorf("%s has no %s image (available: %s)", image, c.Platform, strings.Join(platforms, ", "))
}

// verboseManifest is the part of `docker manifest inspect -v` output needed
// here. A multi-platform image yields an array of these, a single-platform
// image one object.
type verboseManifest struct {
	Descriptor struct {
		Platform *struct {
			OS           string `json:"os"`
			Architecture string `json:"architecture"`
		} `json:"platform"`
	} `json:"Descriptor"`
}

// manifestPlatforms returns the "os/arch" pairs a verbose manifest lists.
// Attestation entries (unknown/unknown) are left out.
func manifestPlatforms(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	var entries []verboseManifest
	if strings.HasPrefix(raw, "[") {
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			return nil, err
		}
	} else {
		var one verboseManifest
		if err := json.Unmarshal([]byte(raw), &one); err != nil {
			return nil, err
		}
		entries = []verboseManifest{one}
	}
	var out []string
	for _, e := range entries {
		p := e.Descriptor.Platform
		if p == nil || p.OS == "unknown" {
			continue
		}
		out = append(out, p.OS+"/"+p.Architecture)
	}
	return out, nil
}

// uniqueLines splits command output into its distinct non-empty lines.
func uniqueLines(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !seen[line] {
			seen[line] = true
			out = append(out, line)
		}
	}
	return out
}
