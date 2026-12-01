package file

import (
	"testing"

	"github.com/golang-jwt/jwt"

	"github.com/erda-project/erda/apistructs"
	"github.com/erda-project/erda/pkg/oauth2"
)

func TestRuntimeFileAllowed(t *testing.T) {
	claims := func(audience string, metadata map[string]string) *oauth2.JWTAccessClaims {
		return &oauth2.JWTAccessClaims{
			StandardClaims: jwt.StandardClaims{Audience: audience},
			Payload:        apistructs.OAuth2TokenPayload{Metadata: metadata},
		}
	}
	orchestrator := map[string]string{"RuntimeID": "1", "FileIDs": "uuid-a,uuid-b"}

	if !runtimeFileAllowed(claims("orchestrator", orchestrator), "uuid-a") {
		t.Fatal("file listed in the token must be allowed")
	}
	if !runtimeFileAllowed(claims("orchestrator", map[string]string{"runtimeid": "1", "fileids": "uuid-a"}), "uuid-a") {
		t.Fatal("metadata lookup must be case-insensitive")
	}
	if runtimeFileAllowed(claims("orchestrator", orchestrator), "uuid-c") {
		t.Fatal("file outside the list must be rejected")
	}
	if runtimeFileAllowed(claims("openapi", orchestrator), "uuid-a") {
		t.Fatal("non-orchestrator tokens must be rejected")
	}
	if runtimeFileAllowed(claims("orchestrator", map[string]string{"RuntimeID": "1"}), "uuid-a") {
		t.Fatal("tokens without file ids must be rejected")
	}
	if runtimeFileAllowed(claims("orchestrator", map[string]string{"FileIDs": "uuid-a"}), "uuid-a") {
		t.Fatal("tokens without a runtime id must be rejected")
	}
}
