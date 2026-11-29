package app

import (
	"fmt"
	"io"

	"alfheim/installer/internal/features/provisioning"
)

// printNativeClient tells the operator the native app client id (#896), which
// the iPad, iOS and Android apps use for their PKCE sign-in. An empty id means
// the client could not be reconciled, which the warnings already report.
func printNativeClient(w io.Writer, clientID string) {
	if clientID == "" {
		return
	}
	fmt.Fprintf(w, "  Native apps: %s=%s (redirect %s)\n",
		provisioning.NativeClientIDEnvKey, clientID, provisioning.NativeRedirectURI)
}
