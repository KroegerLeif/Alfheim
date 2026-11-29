package preflight

import (
	"context"
	"fmt"
	"io"

	"alfheim/installer/internal/features/tls"
)

// DNSCheck verifies the DNS provider token against the hosts Caddy must
// certify, for the DNS-01 strategies. It wraps tls.Preflight so the token
// problem is reported together with every other preflight failure.
type DNSCheck struct {
	Preflight tls.Preflight
	Config    tls.Config
	Hosts     []string
	// Warn receives the problems that do not block the install (for example
	// leftover challenge records). Nil drops them.
	Warn io.Writer
}

// Name implements Check.
func (DNSCheck) Name() string { return "dns" }

// Run implements Check.
func (c DNSCheck) Run(ctx context.Context) error {
	warnings, err := c.Preflight.Check(ctx, c.Config, c.Hosts)
	if c.Warn != nil {
		for _, w := range warnings {
			fmt.Fprintf(c.Warn, "Warning: %s\n", w)
		}
	}
	return err
}
