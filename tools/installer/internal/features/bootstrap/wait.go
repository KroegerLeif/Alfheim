package bootstrap

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"alfheim/installer/internal/shared/runner"
)

const (
	// pollInterval is how often container health is sampled.
	pollInterval = 3 * time.Second
	// statusInterval is how often a long wait prints what it is waiting on.
	statusInterval = 15 * time.Second
	// maxRestarts is how many restarts during one wait mark a container as
	// crash-looping. A dependency settling may cost one or two.
	maxRestarts = 3
	// crashLogLines is how much of a failed container's log is shown.
	crashLogLines = 30
)

// clock abstracts time so the timeout path is testable without real waiting.
type clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

// realClock is the production clock.
type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// Sleep waits for d, or returns early when ctx is cancelled.
func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// healthState is the normalised status of a container.
type healthState int

const (
	healthPending healthState = iota
	healthReady
	healthFailed
)

// probeResult is one sample of a container's state.
type probeResult struct {
	state healthState
	// detail is the Docker state or health status, for messages.
	detail string
	// restarts is the container's restart count.
	restarts int
}

// waitHealthy blocks until the target reports healthy, or fails. While it
// waits it prints what it is waiting on every statusInterval, and a
// container that restarts maxRestarts times is reported at once with its
// last log lines instead of after the full timeout (issue #455).
//
// A container without a healthcheck is considered ready as soon as it runs,
// which matches how the previous shell installer behaved.
func (o *Orchestrator) waitHealthy(ctx context.Context, target HealthTarget) error {
	started := o.clock.Now()
	deadline := started.Add(target.Timeout)
	nextStatus := started.Add(statusInterval)
	baseline := -1

	for {
		p, err := o.probe(ctx, target.Container)
		if err != nil {
			return err
		}
		if baseline < 0 {
			baseline = p.restarts
		}

		switch {
		case p.state == healthReady:
			o.logf("  %s is ready", target.Label)
			return nil
		case p.state == healthFailed:
			return fmt.Errorf("bootstrap: %s failed to start (%s); inspect it with: docker logs %s",
				target.Label, p.detail, target.Container)
		case p.restarts-baseline >= maxRestarts:
			return fmt.Errorf("bootstrap: %s is crash-looping (restarted %d times while waiting)%s",
				target.Label, p.restarts-baseline, o.lastLogs(ctx, target.Container))
		}

		now := o.clock.Now()
		if !now.Before(deadline) {
			return fmt.Errorf("bootstrap: timed out after %s waiting for %s; inspect it with: docker logs %s",
				target.Timeout, target.Label, target.Container)
		}
		if !now.Before(nextStatus) {
			o.logf("  waiting for %s: %s, %ds", target.Label, orPending(p.detail), int(now.Sub(started).Seconds()))
			nextStatus = now.Add(statusInterval)
		}
		if err := o.clock.Sleep(ctx, pollInterval); err != nil {
			return err
		}
	}
}

// lastLogs returns the container's last log lines as an error suffix, or a
// hint to read them when they cannot be fetched.
func (o *Orchestrator) lastLogs(ctx context.Context, container string) string {
	res, err := o.runner.Run(ctx, runner.Command{
		Name: "docker", Args: []string{"logs", "--tail", strconv.Itoa(crashLogLines), container},
	})
	if err != nil || res.ExitCode != 0 {
		return "; inspect it with: docker logs " + container
	}
	logs := strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
	return fmt.Sprintf("; its last log lines:\n%s", logs)
}

// orPending names an empty state, which Docker reports while it settles.
func orPending(detail string) string {
	if detail == "" {
		return "not started yet"
	}
	return detail
}

// probe reports the current state of a container.
func (o *Orchestrator) probe(ctx context.Context, container string) (probeResult, error) {
	res, err := o.runner.Run(ctx, runner.Command{
		Name: "docker",
		Args: []string{
			"inspect", "--format",
			"{{.State.Status}}|{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}|{{.RestartCount}}",
			container,
		},
	})
	if err != nil {
		return probeResult{}, fmt.Errorf("bootstrap: inspect %s: %w", container, err)
	}
	// A container that has not been created yet is simply not ready.
	if res.ExitCode != 0 {
		return probeResult{state: healthPending}, nil
	}

	parts := strings.Split(strings.TrimSpace(res.Stdout), "|")
	for len(parts) < 3 {
		parts = append(parts, "")
	}
	status, health := parts[0], parts[1]
	out := probeResult{}
	// A missing count (an older format, a test double) means no restart.
	if n, err := strconv.Atoi(parts[2]); err == nil {
		out.restarts = n
	}

	switch status {
	case "exited", "dead":
		out.state, out.detail = healthFailed, "container "+status
	case "running":
		switch health {
		case "healthy", "none":
			out.state = healthReady
		case "unhealthy":
			out.state, out.detail = healthFailed, "healthcheck reported unhealthy"
		default:
			// "starting", or an empty value while Docker settles.
			out.state, out.detail = healthPending, health
		}
	default:
		// "created", "restarting": still pending, but restarts are counted.
		out.state, out.detail = healthPending, status
	}
	return out, nil
}
