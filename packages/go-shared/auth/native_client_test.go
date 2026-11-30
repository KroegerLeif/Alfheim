package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// TestAuthenticateMiddleware_NativeClientTokens covers #896: a token of the
// native app client is accepted when its audience contains the project id,
// whatever azp says, and rejected when it was issued for another project.
func TestAuthenticateMiddleware_NativeClientTokens(t *testing.T) {
	issuer := newFakeIssuer(t, false)
	key := newRSAKey(t)
	issuer.addKey("k1", key)
	a := newTestAuthenticator(t, issuer)

	for name, tc := range map[string]struct {
		aud  []string
		want int
	}{
		"project audience": {aud: []string{"native-client", testAudience}, want: http.StatusOK},
		"foreign audience": {aud: []string{"native-client", "other-project"}, want: http.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			signed := signToken(t, &tokenSpec{claims: jwt.MapClaims{
				"sub": "user-1", "iss": issuer.server.URL, "aud": tc.aud, "azp": "native-client",
				"exp": time.Now().Add(time.Hour).Unix(),
			}}, key)
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "Bearer "+signed)
			rec := httptest.NewRecorder()
			a.AuthenticateMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}
