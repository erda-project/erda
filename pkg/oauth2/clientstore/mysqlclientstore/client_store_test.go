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

package mysqlclientstore

import "testing"

func TestGetByIDWithEmptyID(t *testing.T) {
	store := &ClientStore{}
	client, err := store.GetByID("")
	if err != nil {
		t.Fatalf("empty client id must not fail: %v", err)
	}
	if client != nil {
		t.Fatalf("empty client id must return a nil client, got %#v", client)
	}
}
