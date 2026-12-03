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
	"bytes"
	"encoding/base64"
	"encoding/json"
	stdErrors "errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt"
	"github.com/sirupsen/logrus"
	"gopkg.in/oauth2.v3"
	"gopkg.in/oauth2.v3/errors"
	"gopkg.in/oauth2.v3/manage"
	"gopkg.in/oauth2.v3/server"

	"github.com/erda-project/erda/pkg/oauth2/clientstore/mysqlclientstore"
	"github.com/erda-project/erda/pkg/oauth2/tokenstore/mysqltokenstore"
)

type OAuth2Server struct {
	srv         *server.Server
	clientStore *mysqlclientstore.ClientStore
}

func (o *OAuth2Server) Server() *server.Server {
	return o.srv
}

func NewOAuth2Server() *OAuth2Server {
	manager := manage.NewDefaultManager()
	manager.SetClientTokenCfg(&manage.Config{
		AccessTokenExp:    time.Hour * 1,
		RefreshTokenExp:   0,
		IsGenerateRefresh: false,
	})

	clientStore, err := mysqlclientstore.NewClientStore()
	if err != nil {
		panic(err)
	}
	manager.MustClientStorage(clientStore, nil)
	manager.MustTokenStorage(mysqltokenstore.NewTokenStore(mysqltokenstore.WithTokenStoreGCInterval(time.Second * 30)))

	// jwt token generate
	keyRing, err := LoadKeyRingFromEnv()
	if err != nil {
		panic(fmt.Errorf("oauth2 jwt signing key is not ready: %w", err))
	}
	SetDefaultKeyRing(keyRing)
	manager.MapAccessGenerate(NewJWTAccessGenerate(keyRing.CurrentKey(), jwt.SigningMethodHS512))

	srv := server.NewDefaultServer(manager)
	srv.SetAllowGetAccessRequest(false) // POST
	srv.SetClientInfoHandler(server.ClientFormHandler)

	// logger
	srv.SetInternalErrorHandler(func(err error) (re *errors.Response) {
		if stdErrors.Is(err, ErrTokenPayloadRejected) {
			// A rejected payload is a client mistake, not a server failure.
			return &errors.Response{Error: err, StatusCode: http.StatusBadRequest}
		}
		logrus.Errorf("oauth2 server internal err: %v", err)
		re = &errors.Response{Error: err}
		return
	})
	srv.SetResponseErrorHandler(func(re *errors.Response) {
		logrus.Errorf("oauth2 server response err: %v", re.Error.Error())
	})

	return &OAuth2Server{
		srv:         srv,
		clientStore: clientStore,
	}
}

// {{openapi}}/oauth2/token?grant_type=client_credentials&client_id=<client-id>&client_secret=<client-secret>&scope=read
func (o *OAuth2Server) Token(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > maxClientCredentialBodyBytes {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return
	}
	o.rewriteExpiredPreviousSecret(r)
	err := o.srv.HandleTokenRequest(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
	}
}

// maxClientCredentialBodyBytes bounds the form body that is parsed for client
// credentials. The token endpoint only accepts small form bodies; a larger one
// is dropped before it is buffered so a client cannot make core-services
// allocate attacker-sized buffers.
const maxClientCredentialBodyBytes = 1 << 20

// readClientCredentialBody reads and restores a form body within the limit. It
// reports false when the body is larger, in which case the body is replaced by
// an empty one so the oauth2 library rejects the request instead of parsing a
// truncated form.
func readClientCredentialBody(r *http.Request) ([]byte, bool) {
	if r.Body == nil {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxClientCredentialBodyBytes+1))
	if err != nil {
		return nil, false
	}
	if len(body) > maxClientCredentialBodyBytes {
		r.Body = http.NoBody
		r.ContentLength = 0
		return nil, false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	r.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(body)), nil
	}
	return body, true
}

// rewriteExpiredPreviousSecret keeps the old client secret valid during a rotation window.
// The oauth2 client store only exposes one secret, so requests using previous_secret are
// rewritten to the current secret before the library validates the client.
func (o *OAuth2Server) rewriteExpiredPreviousSecret(r *http.Request) {
	if o == nil || o.clientStore == nil {
		return
	}
	clientID, clientSecret, source := extractClientCredentials(r)
	if clientID == "" || clientSecret == "" {
		return
	}
	stored, err := o.clientStore.GetItemByID(clientID)
	if err != nil {
		return
	}
	if stored == nil || stored.PreviousSecret == "" || stored.PreviousSecret != clientSecret {
		return
	}
	if stored.PreviousSecretExpiresAt == nil || time.Now().After(*stored.PreviousSecretExpiresAt) {
		return
	}
	switch source {
	case "basic":
		r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(clientID+":"+stored.Secret)))
	case "query":
		values := r.URL.Query()
		values.Set("client_secret", stored.Secret)
		r.URL.RawQuery = values.Encode()
	case "form":
		body, ok := readClientCredentialBody(r)
		if !ok {
			return
		}
		values, err := url.ParseQuery(string(body))
		if err != nil {
			return
		}
		values.Set("client_secret", stored.Secret)
		rewritten := []byte(values.Encode())
		r.Body = io.NopCloser(bytes.NewReader(rewritten))
		r.ContentLength = int64(len(rewritten))
		r.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(rewritten)), nil
		}
	}
}

func extractClientCredentials(r *http.Request) (clientID, clientSecret, source string) {
	if username, password, ok := r.BasicAuth(); ok {
		return username, password, "basic"
	}
	if id := r.URL.Query().Get("client_id"); id != "" {
		return id, r.URL.Query().Get("client_secret"), "query"
	}
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/x-www-form-urlencoded") && r.Body != nil {
		body, ok := readClientCredentialBody(r)
		if !ok {
			return "", "", ""
		}
		values, err := url.ParseQuery(string(body))
		if err != nil {
			return "", "", ""
		}
		return values.Get("client_id"), values.Get("client_secret"), "form"
	}
	return "", "", ""
}

// {{openapi}}/oauth2/invalidate_token?access_token=xxx
func (o *OAuth2Server) InvalidateToken(w http.ResponseWriter, r *http.Request) {
	ti, err := o.srv.ValidationBearerToken(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// remote from store
	err = o.srv.Manager.RemoveAccessToken(ti.GetAccess())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(o, w, ti)
}

// {{openapi}}/oauth2/validate_token?access_token=xxx
func (o *OAuth2Server) ValidateToken(w http.ResponseWriter, r *http.Request) {
	ti, err := o.srv.ValidationBearerToken(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	writeJSON(o, w, ti)
}

func writeJSON(o *OAuth2Server, w http.ResponseWriter, tokenInfo oauth2.TokenInfo) {
	tokenData := o.srv.GetTokenData(tokenInfo)
	expiresAt := tokenInfo.GetAccessCreateAt().Add(tokenInfo.GetAccessExpiresIn())
	tokenData["expiresAt"] = expiresAt.Format(time.RFC3339)
	w.Header().Set("Content-Type", "application/json")
	b, _ := json.Marshal(&tokenData)
	w.Write(b)
}
