// Package preflight checks, before the installer writes anything, that an
// installation can succeed: the files compose.prod.yaml bind-mounts, the
// environment it will be started with, the images for this host's
// architecture, free disk space and the DNS provider token. Every check runs,
// and every failure is reported in one go, so an operator fixes all problems
// at once instead of discovering them one attempt at a time (issue #446).
package preflight

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Check is one independent readiness test. Run returns nil when the check
// passes; a check that finds several problems returns them with errors.Join,
// and each is reported as its own line.
type Check interface {
	// Name is the short label shown in front of every problem the check finds.
	Name() string
	// Run performs the check. It must not change the installation root.
	Run(ctx context.Context) error
}

// Problem is one failure found by a check.
type Problem struct {
	Check string
	Err   error
}

// Failed is returned by Preflight.Run when at least one check failed.
type Failed struct {
	Problems []Problem
}

// Error lists every problem on its own line.
func (f *Failed) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "preflight found %d problem(s):", len(f.Problems))
	for _, p := range f.Problems {
		fmt.Fprintf(&b, "\n  - %s: %v", p.Check, p.Err)
	}
	return b.String()
}

// Preflight runs a fixed list of checks.
type Preflight struct {
	// Checks are run in order; none is skipped because an earlier one failed.
	Checks []Check
	// Log receives one progress line per check. Nil keeps it quiet.
	Log io.Writer
}

// Run executes every check and returns a *Failed error listing every problem,
// or nil when all checks pass. A cancelled context stops the run at once and
// is returned as is, so an interrupt is never mistaken for a failed check.
func (p Preflight) Run(ctx context.Context) error {
	var problems []Problem
	for _, check := range p.Checks {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := check.Run(ctx)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		found := split(err)
		p.logf("  %-8s %s", status(found), check.Name())
		for _, e := range found {
			problems = append(problems, Problem{Check: check.Name(), Err: e})
		}
	}
	if len(problems) > 0 {
		return &Failed{Problems: problems}
	}
	return nil
}

// split flattens a joined error into its parts; nil yields none.
func split(err error) []error {
	if err == nil {
		return nil
	}
	var joined interface{ Unwrap() []error }
	if errors.As(err, &joined) {
		return joined.Unwrap()
	}
	return []error{err}
}

// status renders the progress word for a check's outcome.
func status(problems []error) string {
	if len(problems) == 0 {
		return "ok"
	}
	return "FAILED"
}

// logf writes one progress line when a log is attached.
func (p Preflight) logf(format string, args ...any) {
	if p.Log != nil {
		fmt.Fprintf(p.Log, format+"\n", args...)
	}
}
