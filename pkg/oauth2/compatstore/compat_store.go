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

// Package compatstore keeps the whitelist of access tokens that were issued
// before the platform JWT signing key existed. Those tokens carry no kid and
// cannot be verified by any key the platform holds, so they stay valid only
// while their hash is present in this table. Removing the row revokes the
// token.
package compatstore

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"

	"github.com/jinzhu/gorm"
	"github.com/sirupsen/logrus"

	"github.com/erda-project/erda/pkg/database/dbengine"
)

// legacyTokenPattern matches the JWT header of tokens signed before the kid was
// introduced: {"alg":"HS512","typ":"JWT"}. Tokens signed by the platform key
// always carry a kid, so this pattern only selects legacy tokens.
const legacyTokenPattern = "eyJhbGciOiJIUzUxMiIsInR5cCI6IkpXVCJ9.%"

// Token is a whitelisted legacy access token.
type Token struct {
	TokenHash string    `gorm:"column:token_hash;primary_key;type:char(64)"`
	ClientID  string    `gorm:"column:client_id;type:varchar(64);not null;default:''"`
	CreatedAt time.Time `gorm:"column:created_at;not null"`
}

// TableName returns the table that backs the whitelist.
func (Token) TableName() string { return "erda_token_compat" }

// Store reads and maintains the whitelist.
type Store struct {
	db *gorm.DB
}

var (
	storeOnce    sync.Once
	defaultStore *Store
)

// Open returns the process wide store. A missing database is not fatal: the
// whitelist is an optional compatibility path, so callers treat a nil store as
// "nothing is whitelisted".
func Open() *Store {
	storeOnce.Do(func() {
		engine, err := dbengine.Open()
		if err != nil {
			logrus.Errorf("failed to open database for the token compatibility whitelist, legacy tokens will not be accepted: %v", err)
			return
		}
		defaultStore = &Store{db: engine.DB}
	})
	return defaultStore
}

// Hash returns the hex encoded sha256 of an access token.
func Hash(accessToken string) string {
	sum := sha256.Sum256([]byte(accessToken))
	return hex.EncodeToString(sum[:])
}

// ClientID returns the client the whitelisted token was issued for. The second
// return value reports whether the token is whitelisted at all.
func (s *Store) ClientID(accessToken string) (string, bool, error) {
	if s == nil || accessToken == "" {
		return "", false, nil
	}
	var token Token
	err := s.db.Where("token_hash = ?", Hash(accessToken)).First(&token).Error
	if err == gorm.ErrRecordNotFound {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return token.ClientID, true, nil
}

// Delete removes a token from the whitelist, revoking it.
func (s *Store) Delete(accessToken string) error {
	if s == nil || accessToken == "" {
		return nil
	}
	return s.db.Where("token_hash = ?", Hash(accessToken)).Delete(&Token{}).Error
}

// Backfill whitelists every legacy token that is still stored in erda_token.
// It is idempotent and safe to run on every start: tokens that were already
// revoked are gone from erda_token, so they are not whitelisted again.
func (s *Store) Backfill() (int64, error) {
	if s == nil {
		return 0, nil
	}
	result := s.db.Exec("INSERT IGNORE INTO `erda_token_compat` (`token_hash`, `client_id`) "+
		"SELECT SHA2(`access_key`, 256), IFNULL(JSON_UNQUOTE(JSON_EXTRACT(`data`, '$.tokenInfo.ClientID')), '') "+
		"FROM `erda_token` WHERE `type` = ? AND `access_key` <> '' AND `access_key` LIKE ?",
		"OAuth2", legacyTokenPattern)
	return result.RowsAffected, result.Error
}
