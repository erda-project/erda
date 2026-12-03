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
	"encoding/json"
	errs "errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/golang-jwt/jwt"
	"github.com/sirupsen/logrus"
	"gopkg.in/oauth2.v3"
	"gopkg.in/oauth2.v3/errors"
	"gopkg.in/oauth2.v3/utils/uuid"

	"github.com/erda-project/erda/apistructs"
	"github.com/erda-project/erda/pkg/oauth2/compatstore"
)

// ErrTokenPayloadRejected marks a token request whose payload violates the
// per-client policy. It is a client error, not a server failure.
var ErrTokenPayloadRejected = errs.New("token payload rejected")

// JWTAccessClaims jwt claims
type JWTAccessClaims struct {
	jwt.StandardClaims
	Payload apistructs.OAuth2TokenPayload `json:"payload"`
}

// Valid claims verification
func (a *JWTAccessClaims) Valid() error {
	if a.ExpiresAt == 0 {
		return nil
	}
	if time.Unix(a.ExpiresAt, 0).Before(time.Now()) {
		return errors.ErrInvalidAccessToken
	}
	return nil
}

// NewJWTAccessGenerate create to generate the jwt access token instance
func NewJWTAccessGenerate(key []byte, method jwt.SigningMethod) *JWTAccessGenerate {
	return &JWTAccessGenerate{
		SignedKey:    key,
		SignedMethod: method,
		KeyID:        fingerprint(key),
	}
}

// JWTAccessGenerate generate the jwt access token
type JWTAccessGenerate struct {
	SignedKey    []byte
	SignedMethod jwt.SigningMethod
	KeyID        string
}

// Token based on the UUID generated token
func (a *JWTAccessGenerate) Token(data *oauth2.GenerateBasic, isGenRefresh bool) (string, string, error) {
	// payload from request body
	var payload apistructs.OAuth2TokenPayload
	if err := json.NewDecoder(data.Request.Body).Decode(&payload); err != nil && err != io.EOF {
		return "", "", fmt.Errorf("failed to json decode payload from request body, err: %v", err)
	}
	clientID := ""
	if data.Client != nil {
		clientID = data.Client.GetID()
	}
	if err := validateOAuth2TokenPayload(clientID, &payload); err != nil {
		return "", "", err
	}

	// expire_in
	if payload.AccessTokenExpiredIn == "" {
		return "", "", fmt.Errorf("accessTokenExpiredIn is required")
	} else {
		expiredIn, err := time.ParseDuration(payload.AccessTokenExpiredIn)
		if err != nil {
			return "", "", fmt.Errorf("failed to parse accessTokenExpiredIn from request body, err: %v", err)
		}
		// oauth2 框架没有为 client_credentials 类型提供 per_token 级别的 handler，只能在每个 token generator 里修改
		data.TokenInfo.SetAccessExpiresIn(expiredIn)
	}

	// jwt payload
	claims := &JWTAccessClaims{
		StandardClaims: jwt.StandardClaims{
			Audience: data.Client.GetID(),
			Subject:  data.UserID,
			ExpiresAt: func() int64 {
				if data.TokenInfo.GetAccessExpiresIn() == 0 {
					return 0
				}
				return data.TokenInfo.GetAccessCreateAt().Add(data.TokenInfo.GetAccessExpiresIn()).Unix()
			}(),
		},
	}
	claims.Payload = payload

	token := jwt.NewWithClaims(a.SignedMethod, claims)
	if a.KeyID != "" {
		token.Header["kid"] = a.KeyID
	}
	var key interface{}
	if a.isEs() {
		v, err := jwt.ParseECPrivateKeyFromPEM(a.SignedKey)
		if err != nil {
			return "", "", err
		}
		key = v
	} else if a.isRsOrPS() {
		v, err := jwt.ParseRSAPrivateKeyFromPEM(a.SignedKey)
		if err != nil {
			return "", "", err
		}
		key = v
	} else if a.isHs() {
		key = a.SignedKey
	} else {
		return "", "", errs.New("unsupported sign method")
	}

	access, err := token.SignedString(key)
	if err != nil {
		return "", "", err
	}
	refresh := ""

	if isGenRefresh {
		refresh = base64.URLEncoding.EncodeToString(uuid.NewSHA1(uuid.Must(uuid.NewRandom()), []byte(access)).Bytes())
		refresh = strings.ToUpper(strings.TrimRight(refresh, "="))
	}

	return access, refresh, nil
}

var oauth2MetadataAllowlist = map[string]map[string]struct{}{
	"openapi": {
		"user-id": {},
	},
	"pipeline": {
		"user-id":                {},
		"org-id":                 {},
		"internal-client":        {},
		"internal-action-client": {},
		"pipelineid":             {},
		"taskid":                 {},
	},
	"orchestrator": {
		"internal-client": {},
		"org-id":          {},
		"runtimeid":       {},
		"fileids":         {},
	},
	"action-runner": {
		"user-id": {},
	},
	"fdp": {
		"uuid":            {},
		"user-id":         {},
		"org-id":          {},
		"internal-client": {},
	},
	"elf": {
		"user-id":         {},
		"org-id":          {},
		"internal-client": {},
	},
}

func validateOAuth2TokenPayload(clientID string, payload *apistructs.OAuth2TokenPayload) error {
	if payload == nil {
		return nil
	}
	if payload.AllowAccessAllAPIs && clientID != "openapi" {
		return fmt.Errorf("%w: allowAccessAllApIs is not permitted for client %q", ErrTokenPayloadRejected, clientID)
	}
	allowed, known := oauth2MetadataAllowlist[clientID]
	if !known {
		// The gateway copies user-id and org-id from the token metadata into the
		// request identity headers, so a client that is not listed here must not
		// be able to set any metadata at all.
		if len(payload.Metadata) == 0 {
			return nil
		}
		return fmt.Errorf("%w: client %q is not allowed to request token metadata", ErrTokenPayloadRejected, clientID)
	}
	for key := range payload.Metadata {
		if _, ok := allowed[strings.ToLower(key)]; !ok {
			return fmt.Errorf("%w: metadata key %q is not permitted for client %q", ErrTokenPayloadRejected, key, clientID)
		}
	}
	return nil
}

func (a *JWTAccessGenerate) isEs() bool {
	return strings.HasPrefix(a.SignedMethod.Alg(), "ES")
}

func (a *JWTAccessGenerate) isRsOrPS() bool {
	isRs := strings.HasPrefix(a.SignedMethod.Alg(), "RS")
	isPs := strings.HasPrefix(a.SignedMethod.Alg(), "PS")
	return isRs || isPs
}

func (a *JWTAccessGenerate) isHs() bool {
	return strings.HasPrefix(a.SignedMethod.Alg(), "HS")
}

func ParseJWTAccess(access string) (*JWTAccessClaims, error) {
	ring, err := defaultRing()
	if err != nil {
		logrus.Errorf("jwt key ring is not configured: %v", err)
		return nil, fmt.Errorf("invalid access token")
	}
	for _, candidate := range ring.VerifyCandidates() {
		claims := &JWTAccessClaims{}
		token, err := jwt.ParseWithClaims(access, claims, func(t *jwt.Token) (interface{}, error) {
			if t.Method != jwt.SigningMethodHS512 {
				return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
			}
			if kid, ok := t.Header["kid"].(string); ok && kid != "" && kid != candidate.ID {
				return nil, fmt.Errorf("kid mismatch")
			}
			return candidate.Key, nil
		})
		if err == nil && token.Valid {
			return claims, nil
		}
	}
	if claims, ok := whitelistedClaims(access); ok {
		return claims, nil
	}
	return nil, fmt.Errorf("invalid access token")
}

// IsWhitelisted reports whether the token is still accepted because it was
// issued before the platform signing key existed. Such tokens can be revoked
// by removing their whitelist row.
func IsWhitelisted(access string) bool {
	_, ok := whitelistedClaims(access)
	return ok
}

// whitelistedClaims accepts a legacy token when its hash is whitelisted. The
// signature cannot be checked, so the claims are parsed without verification
// and the parts that still protect the token are enforced here: expiry and the
// client the token was issued for.
func whitelistedClaims(access string) (*JWTAccessClaims, bool) {
	claims := &JWTAccessClaims{}
	token, _, err := new(jwt.Parser).ParseUnverified(access, claims)
	if err != nil {
		return nil, false
	}
	// Tokens signed by the platform key carry a kid and must verify with it.
	if _, hasKid := token.Header["kid"]; hasKid {
		return nil, false
	}
	if err := claims.Valid(); err != nil {
		return nil, false
	}
	clientID, whitelisted, err := compatstore.Open().ClientID(access)
	if err != nil {
		logrus.Errorf("failed to look up the token compatibility whitelist: %v", err)
		return nil, false
	}
	if !whitelisted || claims.Audience != clientID {
		return nil, false
	}
	return claims, true
}
