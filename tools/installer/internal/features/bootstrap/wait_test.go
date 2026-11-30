package bootstrap

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"alfheim/installer/internal/shared/runner"
)

// sequenceRunner answers successive inspect calls from a list, repeating the
// last answer, and serves a fixed log for docker logs.
type sequenceRunner struct {
	*runner.RecordingRunner
	inspect []string
	logs    runner.Result
	calls   int
}

func (s *sequenceRunner) Run(ctx context.Context, cmd runner.Command) (runner.Result, error) {
	if len(cmd.Args) > 0 && cmd.Args[0] == "logs" {
		return s.logs, nil
	}
	if len(cmd.Args) > 0 && cmd.Args[0] == "inspect" {
		i := min(s.calls, len(s.inspect)-1)
		s.calls++
		return runner.Result{Stdout: s.inspect[i]}, nil
	}
	return s.RecordingRunner.Run(ctx, cmd)
}

func newSequence(logs runner.Result, inspect ...string) *sequenceRunner {
	return &sequenceRunner{RecordingRunner: runner.NewRecording(nil), inspect: inspect, logs: logs}
}

var zitadelTarget = HealthTarget{Container: "alfheim_zitadel", Label: "Zitadel", Timeout: 300 * time.Second}

func TestWaitHealthyReportsACrashLoopWithItsLogs(t *testing.T) {
	r := newSequence(runner.Result{Stdout: "panic: cannot connect to postgres"},
		"running|starting|2", "restarting|starting|3", "running|starting|4", "restarting|starting|5")
	o, clk := newTestOrchestrator(r)

	err := o.waitHealthy(context.Background(), zitadelTarget)
	if err == nil || !strings.Contains(err.Error(), "crash-looping (restarted 3 times") ||
		!strings.Contains(err.Error(), "panic: cannot connect to postgres") {
		t.Fatalf("err = %v", err)
	}
	if clk.now.Sub(newFakeClock().now) > 30*time.Second {
		t.Errorf("a crash loop took %s to report", clk.now.Sub(newFakeClock().now))
	}
}

func TestWaitHealthyHintsAtTheLogsWhenTheyAreUnavailable(t *testing.T) {
	r := newSequence(runner.Result{ExitCode: 1}, "restarting||0", "restarting||3")
	o, _ := newTestOrchestrator(r)
	err := o.waitHealthy(context.Background(), zitadelTarget)
	if err == nil || !strings.HasSuffix(err.Error(), "inspect it with: docker logs alfheim_zitadel") {
		t.Fatalf("err = %v", err)
	}
}

func TestWaitHealthyPrintsWhatItWaitsOn(t *testing.T) {
	var log bytes.Buffer
	// One sample every pollInterval (3 s): created until 15 s, then starting
	// until 30 s, then healthy.
	r := newSequence(runner.Result{}, "created|starting|0", "created|starting|0", "created|starting|0",
		"created|starting|0", "created|starting|0", "created|starting|0", "running|starting|0",
		"running|starting|0", "running|starting|0", "running|starting|0", "running|starting|0",
		"running|healthy|0")
	o := New(r, testLayout, WithClock(newFakeClock()), WithLogger(&log))

	if err := o.waitHealthy(context.Background(), zitadelTarget); err != nil {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{"waiting for Zitadel: created, 15s", "waiting for Zitadel: starting, 30s", "Zitadel is ready"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, log.String())
		}
	}
}

func TestProbeToleratesAMissingRestartCount(t *testing.T) {
	o, _ := newTestOrchestrator(newSequence(runner.Result{}, "running|healthy"))
	p, err := o.probe(context.Background(), "x")
	if err != nil || p.state != healthReady || p.restarts != 0 {
		t.Fatalf("probe = %+v, %v", p, err)
	}
	if orPending("") != "not started yet" {
		t.Error("an empty state is not named")
	}
}
