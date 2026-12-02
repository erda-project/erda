// Copyright (c) 2021 Terminus, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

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
