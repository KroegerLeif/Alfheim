package bootstrap

import (
	"context"
	"fmt"

	"alfheim/installer/internal/shared/runner"
)

// compose runs one docker compose sub-command against the production file.
func (o *Orchestrator) compose(ctx context.Context, args []string) error {
	return o.composeWith(ctx, args, nil)
}

// pull pulls the images of services (none: the whole stack), reporting each
// finished image as it completes instead of staying silent for minutes.
func (o *Orchestrator) pull(ctx context.Context, services []string) error {
	return o.composeWith(ctx, append([]string{"pull"}, services...), newPullProgress(o.log, services))
}

// composeWith runs a compose sub-command. With a progress writer, standard
// error is streamed into it unbuffered and its tail explains a failure.
func (o *Orchestrator) composeWith(ctx context.Context, args []string, progress *pullProgress) error {
	full := append([]string{"compose", "-f", o.layout.ComposeFile()}, args...)
	cmd := runner.Command{
		Name:   "docker",
		Args:   full,
		Dir:    o.layout.Root,
		Env:    o.env,
		Stdout: o.log,
	}
	if progress != nil {
		cmd.Stderr, cmd.StreamOnly = progress, true
	}

	res, err := o.runner.Run(ctx, cmd)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		detail := res.Stderr
		if progress != nil && progress.Tail() != "" {
			detail = progress.Tail()
		}
		return fmt.Errorf("docker compose %v exited with code %d: %s",
			args, res.ExitCode, trimForError(detail))
	}
	return nil
}

// logf writes a progress line when a logger is attached.
func (o *Orchestrator) logf(format string, args ...any) {
	if o.log == nil {
		return
	}
	fmt.Fprintf(o.log, format+"\n", args...)
}

// trimForError shortens command output so an error stays readable.
func trimForError(s string) string {
	const max = 500
	if len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}
