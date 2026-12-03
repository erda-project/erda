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

package addon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jinzhu/gorm"

	"github.com/erda-project/erda/apistructs"
	"github.com/erda-project/erda/bundle"
	"github.com/erda-project/erda/internal/tools/orchestrator/dbclient"
	"github.com/erda-project/erda/internal/tools/orchestrator/scheduler/impl/servicegroup"
	"github.com/erda-project/erda/pkg/database/dbengine"
	"github.com/erda-project/erda/pkg/discover"
)

type fakeServiceGroup struct {
	servicegroup.ServiceGroup
	sg  apistructs.ServiceGroup
	err error
	got string
}

func (f *fakeServiceGroup) Info(_ context.Context, namespace, name string) (apistructs.ServiceGroup, error) {
	f.got = namespace + "/" + name
	return f.sg, f.err
}

func TestRevokeSourcecovTokenInvalidatesEveryAddonToken(t *testing.T) {
	var (
		mu     sync.Mutex
		tokens []string
	)
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sql mock: %v", err)
	}
	defer sqlDB.Close()
	mock.ExpectExec("DELETE FROM `erda_token_compat`").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("DELETE FROM `erda_token`").WillReturnResult(sqlmock.NewResult(0, 0))
	gormDB, err := gorm.Open("mysql", sqlDB)
	if err != nil {
		t.Fatalf("open gorm on sql mock: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		tokens = append(tokens, r.URL.Query().Get("access_token"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	t.Setenv(discover.EnvErdaServer, srv.URL)

	sg := &fakeServiceGroup{sg: apistructs.ServiceGroup{
		Dice: apistructs.Dice{
			Services: []apistructs.Service{
				{Name: "agent", Env: map[string]string{"CENTER_TOKEN": "legacy-token"}},
				{Name: "sidecar", Env: map[string]string{"OTHER": "value"}},
			},
		},
	}}
	a := &Addon{
		db:               &dbclient.DBClient{DBEngine: &dbengine.DBEngine{DB: gormDB}},
		bdl:              bundle.New(bundle.WithErdaServer()),
		serviceGroupImpl: sg,
	}

	a.revokeSourcecovToken(&dbclient.AddonInstance{ID: "addon-1", Namespace: "addon-ns", ScheduleName: "sourcecov"})

	if sg.got != "addon-ns/sourcecov" {
		t.Fatalf("unexpected service group inspected: %q", sg.got)
	}
	if len(tokens) != 1 || tokens[0] != "legacy-token" {
		t.Fatalf("expected the addon token to be invalidated, got %v", tokens)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expected the whitelist entry to be removed: %v", err)
	}
}

func TestRevokeSourcecovTokenSkipsMissingServiceGroup(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	t.Setenv(discover.EnvErdaServer, srv.URL)

	a := &Addon{
		bdl:              bundle.New(bundle.WithErdaServer()),
		serviceGroupImpl: &fakeServiceGroup{err: http.ErrHandlerTimeout},
	}
	a.revokeSourcecovToken(&dbclient.AddonInstance{ID: "addon-1", Namespace: "addon-ns", ScheduleName: "sourcecov"})

	if called {
		t.Fatal("no token must be revoked when the addon is not deployed")
	}
}
