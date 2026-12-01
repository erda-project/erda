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
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	EnvSigningKey          = "OAUTH2_JWT_SIGNING_KEY"
	EnvSigningKeyPrevious  = "OAUTH2_JWT_SIGNING_KEY_PREVIOUS"
	EnvPreviousExpiresAt   = "OAUTH2_JWT_PREVIOUS_KEY_EXPIRES_AT"
	EnvAllowLegacyKey      = "OAUTH2_JWT_ALLOW_LEGACY_KEY"
	minSigningKeyByteSize  = 32
)

type keyCandidate struct {
	ID  string
	Key []byte
}

// KeyRing holds the current signing key and the optional previous key used
// during a rotation window.
type KeyRing struct {
	current           []byte
	currentID         string
	previous          []byte
	previousID        string
	previousExpiresAt time.Time
	allowLegacy       bool
}

var (
	defaultKeyRing     *KeyRing
	defaultKeyRingErr  error
	defaultKeyRingOnce sync.Once
)

// LoadKeyRingFromEnv builds a key ring from environment variables.
func LoadKeyRingFromEnv() (*KeyRing, error) {
	current := strings.TrimSpace(os.Getenv(EnvSigningKey))
	if current == "" {
		return nil, fmt.Errorf("%s is required: JWT signing key must be injected by the installer", EnvSigningKey)
	}
	currentKey, err := decodeKey(current)
	if err != nil {
		return nil, fmt.Errorf("invalid %s: %w", EnvSigningKey, err)
	}
	ring := &KeyRing{
		current:     currentKey,
		currentID:   fingerprint(currentKey),
		allowLegacy: os.Getenv(EnvAllowLegacyKey) != "false",
	}
	if previous := strings.TrimSpace(os.Getenv(EnvSigningKeyPrevious)); previous != "" {
		previousKey, err := decodeKey(previous)
		if err != nil {
			return nil, fmt.Errorf("invalid %s: %w", EnvSigningKeyPrevious, err)
		}
		ring.previous = previousKey
		ring.previousID = fingerprint(previousKey)
		if raw := strings.TrimSpace(os.Getenv(EnvPreviousExpiresAt)); raw != "" {
			expiresAt, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return nil, fmt.Errorf("invalid %s: %w", EnvPreviousExpiresAt, err)
			}
			ring.previousExpiresAt = expiresAt
		}
	}
	return ring, nil
}

// SetDefaultKeyRing injects the process-wide key ring, mainly for the server
// bootstrap and tests.
func SetDefaultKeyRing(ring *KeyRing) {
	defaultKeyRing = ring
	defaultKeyRingErr = nil
	defaultKeyRingOnce.Do(func() {})
}

func defaultRing() (*KeyRing, error) {
	defaultKeyRingOnce.Do(func() {
		defaultKeyRing, defaultKeyRingErr = LoadKeyRingFromEnv()
	})
	if defaultKeyRingErr != nil {
		return nil, defaultKeyRingErr
	}
	return defaultKeyRing, nil
}

func decodeKey(raw string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("must be base64 encoded: %w", err)
	}
	if len(decoded) < minSigningKeyByteSize {
		return nil, fmt.Errorf("must decode to at least %d bytes, got %d", minSigningKeyByteSize, len(decoded))
	}
	return decoded, nil
}

func fingerprint(key []byte) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:])[:8]
}

// CurrentKey returns the key used for signing new tokens.
func (k *KeyRing) CurrentKey() []byte { return k.current }

// CurrentID returns the fingerprint of the current key.
func (k *KeyRing) CurrentID() string { return k.currentID }

// VerifyCandidates returns the keys accepted for verification, in order.
func (k *KeyRing) VerifyCandidates() []keyCandidate {
	candidates := []keyCandidate{{ID: k.currentID, Key: k.current}}
	if len(k.previous) > 0 && (k.previousExpiresAt.IsZero() || time.Now().Before(k.previousExpiresAt)) {
		candidates = append(candidates, keyCandidate{ID: k.previousID, Key: k.previous})
	}
	if k.allowLegacy {
		legacy := []byte(JWTKey)
		candidates = append(candidates, keyCandidate{ID: fingerprint(legacy), Key: legacy})
	}
	return candidates
}

// KeyByID finds a verification key by its fingerprint.
func (k *KeyRing) KeyByID(id string) ([]byte, bool) {
	for _, candidate := range k.VerifyCandidates() {
		if candidate.ID == id {
			return candidate.Key, true
		}
	}
	return nil, false
}
