package bootstrap

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"alfheim/installer/internal/shared/runner"
)

// composePullOutput is plain `docker compose pull` progress as Compose
// writes it to a non-terminal stderr.
const composePullOutput = " postgres-core Pulling \n zitadel Pulling \n caddy Skipped - No image to be pulled \n" +
	" 4abcf2066143 Pulling fs layer \n 4abcf2066143 Downloading [==>    ]  1.2MB/20MB\r" +
	" 4abcf2066143 Pull complete \n postgres-core Pulled \n zitadel Pulled \n zitadel Pulled \n"

func TestPullProgressReportsEachFinishedImage(t *testing.T) {
	var log bytes.Buffer
	p := newPullProgress(&log, nil)
	// Feed it in awkward chunks: progress arrives in arbitrary pieces.
	for _, chunk := range strings.SplitAfter(composePullOutput, "ll") {
		if _, err := p.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	want := "  pulled caddy (1/3)\n  pulled postgres-core (2/3)\n  pulled zitadel (3/3)\n"
	if log.String() != want {
		t.Fatalf("log = %q, want %q", log.String(), want)
	}
	if tail := p.Tail(); !strings.HasSuffix(tail, "zitadel Pulled") || strings.Count(tail, "\n") >= tailLines {
		t.Errorf("tail = %q", tail)
	}
}

func TestPullProgressUsesTheRequestedServiceCount(t *testing.T) {
	var log bytes.Buffer
	p := newPullProgress(&log, []string{"postgres-core", "caddy", "zitadel"})
	if _, err := p.Write([]byte("✔ postgres-core Pulled\n")); err != nil {
		t.Fatal(err)
	}
	if log.String() != "  pulled postgres-core (1/3)\n" {
		t.Fatalf("log = %q", log.String())
	}
}

// streamingRunner writes scripted stderr into the command's Stderr, the way
// ExecRunner streams a real process, and records the command.
type streamingRunner struct {
	stderr string
	exit   int
	cmds   []runner.Command
}

func (s *streamingRunner) Run(_ context.Context, cmd runner.Command) (runner.Result, error) {
	s.cmds = append(s.cmds, cmd)
	if cmd.Stderr != nil {
		if _, err := io.WriteString(cmd.Stderr, s.stderr); err != nil {
			return runner.Result{}, err
		}
	}
	return runner.Result{ExitCode: s.exit}, nil
}

func (s *streamingRunner) LookPath(binary string) (string, error) { return "/usr/bin/" + binary, nil }

func TestPullStreamsProgressAndExplainsAFailure(t *testing.T) {
	var log bytes.Buffer
	r := &streamingRunner{stderr: composePullOutput}
	o := New(r, testLayout, WithLogger(&log))
	if err := o.pull(context.Background(), []string{"postgres-core", "caddy", "zitadel"}); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if !r.cmds[0].StreamOnly || r.cmds[0].Stderr == nil {
		t.Errorf("pull was not streamed: %+v", r.cmds[0])
	}
	if !strings.Contains(log.String(), "pulled zitadel (3/3)") {
		t.Errorf("log = %q", log.String())
	}

	failing := &streamingRunner{stderr: " zitadel Error manifest unknown\n", exit: 1}
	err := New(failing, testLayout).pull(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "zitadel Error manifest unknown") {
		t.Fatalf("err = %v, want the streamed error line", err)
	}
}
