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

package oauth2

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/golang-jwt/jwt"
)

func newTestKey(t *testing.T, seed byte) []byte {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = seed + byte(i)
	}
	return key
}

func signWith(t *testing.T, key []byte, kid string) string {
	t.Helper()
	claims := &JWTAccessClaims{
		StandardClaims: jwt.StandardClaims{
			Audience:  "pipeline",
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	if kid != "" {
		token.Header["kid"] = kid
	}
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func TestKeyRingVerifiesCurrentAndPrevious(t *testing.T) {
	current := newTestKey(t, 1)
	previous := newTestKey(t, 64)
	ring := &KeyRing{
		current:           current,
		currentID:         fingerprint(current),
		previous:          previous,
		previousID:        fingerprint(previous),
		previousExpiresAt: time.Now().Add(time.Hour),
	}
	SetDefaultKeyRing(ring)

	if _, err := ParseJWTAccess(signWith(t, current, ring.currentID)); err != nil {
		t.Fatalf("current key should verify: %v", err)
	}
	if _, err := ParseJWTAccess(signWith(t, previous, ring.previousID)); err != nil {
		t.Fatalf("previous key should verify inside the window: %v", err)
	}
	if _, err := ParseJWTAccess(signWith(t, newTestKey(t, 128), "")); err == nil {
		t.Fatal("unknown key must not verify")
	}
}

func TestKeyRingPreviousExpiry(t *testing.T) {
	current := newTestKey(t, 1)
	previous := newTestKey(t, 64)
	ring := &KeyRing{
		current:           current,
		currentID:         fingerprint(current),
		previous:          previous,
		previousID:        fingerprint(previous),
		previousExpiresAt: time.Now().Add(-time.Minute),
	}
	SetDefaultKeyRing(ring)

	if _, err := ParseJWTAccess(signWith(t, previous, ring.previousID)); err == nil {
		t.Fatal("expired previous key must not verify")
	}
}

func TestKeyRingRejectsKidMismatch(t *testing.T) {
	current := newTestKey(t, 1)
	ring := &KeyRing{current: current, currentID: fingerprint(current)}
	SetDefaultKeyRing(ring)

	if _, err := ParseJWTAccess(signWith(t, current, "deadbeef")); err == nil {
		t.Fatal("token with mismatched kid must not verify")
	}
}

func TestParseJWTAccessRejectsKidlessTokenOutsideTheWhitelist(t *testing.T) {
	current := newTestKey(t, 1)
	SetDefaultKeyRing(&KeyRing{current: current, currentID: fingerprint(current)})

	// The previous hardcoded signing key is gone, so a kid-less token can only
	// be accepted through the compatibility whitelist, which the test database
	// does not provide.
	if _, err := ParseJWTAccess(signWith(t, []byte("openapi_oauth2_token_secret"), "")); err == nil {
		t.Fatal("kid-less token must not verify without a whitelist entry")
	}
	if IsWhitelisted(signWith(t, []byte("openapi_oauth2_token_secret"), "")) {
		t.Fatal("kid-less token must not be whitelisted in a test environment")
	}
}

func TestLoadKeyRingFromEnvRequiresValidKey(t *testing.T) {
	t.Setenv(EnvSigningKey, "")
	if _, err := LoadKeyRingFromEnv(); err == nil {
		t.Fatal("missing key must fail")
	}
	t.Setenv(EnvSigningKey, base64.StdEncoding.EncodeToString([]byte("short")))
	if _, err := LoadKeyRingFromEnv(); err == nil {
		t.Fatal("short key must fail")
	}
	t.Setenv(EnvSigningKey, base64.StdEncoding.EncodeToString(newTestKey(t, 1)))
	ring, err := LoadKeyRingFromEnv()
	if err != nil {
		t.Fatalf("valid key should load: %v", err)
	}
	if len(ring.currentID) != 8 {
		t.Fatalf("unexpected kid: %s", ring.currentID)
	}
}
