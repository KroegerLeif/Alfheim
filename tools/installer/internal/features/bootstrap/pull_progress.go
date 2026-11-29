package bootstrap

import (
	"bytes"
	"fmt"
	"io"
	"strings"
)

// tailLines is how many lines of pull output an error message keeps.
const tailLines = 8

// pullProgress turns the plain progress Docker Compose writes to stderr
// during `docker compose pull` into one line per finished image, for example
// "  pulled zitadel (3/12)", instead of either silence or hundreds of layer
// lines (issue #455). It also keeps the last lines for an error message.
type pullProgress struct {
	log io.Writer
	// expected is the number of services asked for; 0 when the whole stack
	// is pulled and the count is learnt from the output.
	expected int
	started  map[string]bool
	done     map[string]bool
	partial  []byte
	tail     []string
}

// newPullProgress returns a progress writer for a pull of the given
// services (none: every service of the active profiles).
func newPullProgress(log io.Writer, services []string) *pullProgress {
	return &pullProgress{
		log: log, expected: len(services),
		started: map[string]bool{}, done: map[string]bool{},
	}
}

// Write consumes raw compose output. It never fails, so the pull itself is
// never aborted because of how its progress is displayed.
func (p *pullProgress) Write(b []byte) (int, error) {
	p.partial = append(p.partial, b...)
	for {
		i := bytes.IndexAny(p.partial, "\r\n")
		if i < 0 {
			break
		}
		p.line(string(p.partial[:i]))
		p.partial = p.partial[i+1:]
	}
	return len(b), nil
}

// line handles one complete output line. Compose's plain progress names the
// service followed by a one-word state ("zitadel Pulling", "zitadel Pulled");
// layer lines end in other words ("Pull complete", "Pulling fs layer") and
// are only kept for the error tail.
func (p *pullProgress) line(raw string) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return
	}
	p.tail = append(p.tail, text)
	if len(p.tail) > tailLines {
		p.tail = p.tail[1:]
	}

	service, state, ok := serviceState(text)
	if !ok {
		return
	}
	switch state {
	case "Pulling", "Waiting":
		p.started[service] = true
	case "Pulled", "Skipped":
		if p.done[service] {
			return
		}
		p.started[service] = true
		p.done[service] = true
		if p.log != nil {
			fmt.Fprintf(p.log, "  pulled %s (%d/%d)\n", service, len(p.done), p.total())
		}
	}
}

// pullStates are the one-word service states compose reports during a pull.
var pullStates = map[string]bool{"Pulling": true, "Waiting": true, "Pulled": true, "Skipped": true}

// serviceState finds "<service> <State>" in a line, where the state ends the
// line or is followed by a " - reason" ("caddy Skipped - No image to be
// pulled"). A leading status glyph or "[+]" marker is ignored.
func serviceState(text string) (service, state string, ok bool) {
	fields := strings.Fields(strings.TrimLeft(text, "✔✘⠿[]+ "))
	for i := 1; i < len(fields); i++ {
		if pullStates[fields[i]] && (i == len(fields)-1 || fields[i+1] == "-") {
			return fields[i-1], fields[i], true
		}
	}
	return "", "", false
}

// total is the best known number of images in this pull.
func (p *pullProgress) total() int {
	return max(p.expected, len(p.started))
}

// Tail returns the last lines of output, for an error message.
func (p *pullProgress) Tail() string {
	return strings.Join(p.tail, "\n")
}
