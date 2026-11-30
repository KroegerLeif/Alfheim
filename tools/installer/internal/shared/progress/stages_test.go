package progress

import (
	"bytes"
	"testing"
)

func TestStagesNumberEveryStage(t *testing.T) {
	var out bytes.Buffer
	s := NewStages(&out, 2)
	s.Next("Preflight")
	s.Next("Pulling images")
	s.Next("Unexpected extra stage")

	want := "\n[1/2] Preflight\n\n[2/2] Pulling images\n\n[3/3] Unexpected extra stage\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

func TestNilStagesPrintNothing(t *testing.T) {
	var s *Stages
	s.Next("ignored")
	(&Stages{}).Next("ignored too")
}
