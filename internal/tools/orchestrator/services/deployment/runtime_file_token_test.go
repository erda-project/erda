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

package deployment

import (
	"strconv"
	"testing"
	"time"

	"github.com/golang-jwt/jwt"

	"github.com/erda-project/erda/apistructs"
	"github.com/erda-project/erda/pkg/oauth2"
)

func signedFileToken(t *testing.T, metadata map[string]string) string {
	t.Helper()
	claims := &oauth2.JWTAccessClaims{
		StandardClaims: jwt.StandardClaims{
			Audience:  "orchestrator",
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
		},
	}
	claims.Payload = apistructs.OAuth2TokenPayload{Metadata: metadata}
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	signed, err := token.SignedString([]byte("unit-test-signing-key"))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func TestRuntimeFileTokenCovers(t *testing.T) {
	const runtimeID = uint64(42)
	base := map[string]string{
		"internal-client": "orchestrator",
		"RuntimeID":       strconv.FormatUint(runtimeID, 10),
	}

	match := signedFileToken(t, map[string]string{
		"internal-client": "orchestrator",
		"RuntimeID":       strconv.FormatUint(runtimeID, 10),
		"FileIDs":         "uuid-b,uuid-a",
	})
	if !runtimeFileTokenCovers(match, runtimeID, []string{"uuid-a", "uuid-b"}) {
		t.Fatal("token issued for the same file list must be reused")
	}

	legacy := signedFileToken(t, base)
	if runtimeFileTokenCovers(legacy, runtimeID, []string{"uuid-a"}) {
		t.Fatal("token without file ids must be reissued")
	}

	missing := signedFileToken(t, map[string]string{
		"internal-client": "orchestrator",
		"RuntimeID":       strconv.FormatUint(runtimeID, 10),
		"FileIDs":         "uuid-a",
	})
	if runtimeFileTokenCovers(missing, runtimeID, []string{"uuid-a", "uuid-b"}) {
		t.Fatal("token that does not cover every file must be reissued")
	}
	if runtimeFileTokenCovers(missing, runtimeID, []string{"uuid-a", "uuid-b", "uuid-a"}) {
		t.Fatal("token must be reissued when the file list grows")
	}

	otherRuntime := signedFileToken(t, map[string]string{
		"internal-client": "orchestrator",
		"RuntimeID":       "7",
		"FileIDs":         "uuid-a",
	})
	if runtimeFileTokenCovers(otherRuntime, runtimeID, []string{"uuid-a"}) {
		t.Fatal("token of another runtime must be reissued")
	}

	if runtimeFileTokenCovers("not-a-jwt", runtimeID, []string{"uuid-a"}) {
		t.Fatal("unparsable token must be reissued")
	}
}
