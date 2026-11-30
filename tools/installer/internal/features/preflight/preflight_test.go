package preflight

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeCheck returns a fixed error and counts its runs.
type fakeCheck struct {
	name string
	err  error
	runs int
	// cancel, when set, is called during Run to simulate an interrupt.
	cancel context.CancelFunc
}

func (f *fakeCheck) Name() string { return f.name }

func (f *fakeCheck) Run(context.Context) error {
	f.runs++
	if f.cancel != nil {
		f.cancel()
	}
	return f.err
}

func TestRunReportsEveryFailureInOneRun(t *testing.T) {
	files := &fakeCheck{name: "files", err: errors.Join(errors.New("a is missing"), errors.New("b is missing"))}
	compose := &fakeCheck{name: "compose", err: errors.New("variable X is not set")}
	images := &fakeCheck{name: "images"}
	disk := &fakeCheck{name: "disk", err: errors.New("1.0 GiB free")}
	var log bytes.Buffer

	err := Preflight{Checks: []Check{files, compose, images, disk}, Log: &log}.Run(context.Background())

	var failed *Failed
	if !errors.As(err, &failed) {
		t.Fatalf("err = %v, want *Failed", err)
	}
	if len(failed.Problems) != 4 {
		t.Fatalf("problems = %v, want 4 (two files, compose, disk)", failed.Problems)
	}
	for _, c := range []*fakeCheck{files, compose, images, disk} {
		if c.runs != 1 {
			t.Errorf("check %s ran %d times, want 1", c.name, c.runs)
		}
	}
	msg := err.Error()
	for _, want := range []string{
		"preflight found 4 problem(s)", "files: a is missing", "files: b is missing",
		"compose: variable X is not set", "disk: 1.0 GiB free",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q lacks %q", msg, want)
		}
	}
	if !strings.Contains(log.String(), "ok       images") || !strings.Contains(log.String(), "FAILED   disk") {
		t.Errorf("log = %q", log.String())
	}
}

func TestRunPassesWhenEveryCheckPasses(t *testing.T) {
	if err := (Preflight{Checks: []Check{&fakeCheck{name: "a"}, &fakeCheck{name: "b"}}}).Run(context.Background()); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestRunStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	first := &fakeCheck{name: "first", err: errors.New("boom"), cancel: cancel}
	second := &fakeCheck{name: "second"}

	err := Preflight{Checks: []Check{first, second}}.Run(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if second.runs != 0 {
		t.Error("a check ran after the context was cancelled")
	}
}

func TestRunRefusesAnAlreadyCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	check := &fakeCheck{name: "a"}
	if err := (Preflight{Checks: []Check{check}}).Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if check.runs != 0 {
		t.Error("a check ran on a cancelled context")
	}
}
