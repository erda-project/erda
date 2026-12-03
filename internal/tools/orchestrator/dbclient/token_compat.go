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

package dbclient

import "github.com/pkg/errors"

// GetRuntimeFileToken returns the file token currently stored for a runtime.
func (db *DBClient) GetRuntimeFileToken(id uint64) (string, error) {
	var row struct {
		FileToken string `gorm:"column:file_token"`
	}
	if err := db.Table("ps_v2_project_runtimes").Select("file_token").Where("id = ?", id).Find(&row).Error; err != nil {
		return "", errors.Wrapf(err, "failed to get the file token of runtime %d", id)
	}
	return row.FileToken, nil
}

// DeleteTokenCompat removes a legacy access token from the compatibility
// whitelist. Tokens issued before the platform signing key existed are accepted
// without signature verification, so deleting their whitelist entry is what
// revokes them. The token row is removed together with the entry so a later
// run of the whitelist migration has nothing to insert again.
func (db *DBClient) DeleteTokenCompat(accessToken string) error {
	if accessToken == "" {
		return nil
	}
	if err := db.Exec("DELETE FROM `erda_token_compat` WHERE `token_hash` = SHA2(?, 256)", accessToken).Error; err != nil {
		return err
	}
	return db.Exec("DELETE FROM `erda_token` WHERE `type` = 'OAuth2' AND `access_key` = ?", accessToken).Error
}
