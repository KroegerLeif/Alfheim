// Package progress renders the installer's overall stage indicator, the
// "[n/N] name" line that tells an operator where a long install stands and
// how much is left, in the spirit of scripts/up.sh's numbered stages.
package progress

import (
	"fmt"
	"io"
)

// Stages prints numbered stage headers. The zero value prints nothing.
type Stages struct {
	out   io.Writer
	total int
	n     int
}

// NewStages returns a stage indicator for total stages writing to out.
func NewStages(out io.Writer, total int) *Stages {
	return &Stages{out: out, total: total}
}

// Next advances to the next stage and prints its header. A stage beyond the
// announced total raises the total rather than printing "[7/6]".
func (s *Stages) Next(name string) {
	if s == nil || s.out == nil {
		return
	}
	s.n++
	if s.n > s.total {
		s.total = s.n
	}
	fmt.Fprintf(s.out, "\n[%d/%d] %s\n", s.n, s.total, name)
}
