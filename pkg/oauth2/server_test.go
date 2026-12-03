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
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestExtractClientCredentials(t *testing.T) {
	t.Run("basic", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "/oauth2/token", nil)
		req.SetBasicAuth("pipeline", "secret")
		id, secret, source := extractClientCredentials(req)
		if id != "pipeline" || secret != "secret" || source != "basic" {
			t.Fatalf("got id=%q secret=%q source=%q", id, secret, source)
		}
	})

	t.Run("query", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, "/oauth2/token?client_id=pipeline&client_secret=secret", nil)
		id, secret, source := extractClientCredentials(req)
		if id != "pipeline" || secret != "secret" || source != "query" {
			t.Fatalf("got id=%q secret=%q source=%q", id, secret, source)
		}
	})

	t.Run("form", func(t *testing.T) {
		form := url.Values{"client_id": {"pipeline"}, "client_secret": {"secret"}}
		req, _ := http.NewRequest(http.MethodPost, "/oauth2/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		id, secret, source := extractClientCredentials(req)
		if id != "pipeline" || secret != "secret" || source != "form" {
			t.Fatalf("got id=%q secret=%q source=%q", id, secret, source)
		}
	})
}

func TestExtractClientCredentialsRejectsOversizedFormBody(t *testing.T) {
	form := url.Values{
		"client_id":     {"pipeline"},
		"client_secret": {"secret"},
		"padding":       {strings.Repeat("a", maxClientCredentialBodyBytes)},
	}
	req, _ := http.NewRequest(http.MethodPost, "/oauth2/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	id, secret, source := extractClientCredentials(req)
	if id != "" || secret != "" || source != "" {
		t.Fatalf("oversized body must not yield credentials, got id=%q secret=%q source=%q", id, secret, source)
	}

	// The body is dropped so the oauth2 library rejects the request instead of
	// parsing a truncated form.
	rest, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatalf("read replaced body: %v", err)
	}
	if len(rest) != 0 {
		t.Fatalf("body must be emptied, got %d bytes", len(rest))
	}
}
