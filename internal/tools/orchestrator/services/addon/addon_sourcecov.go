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
	"os"
	"strconv"

	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/metadata"

	"github.com/erda-project/erda-infra/pkg/transport"
	orgpb "github.com/erda-project/erda-proto-go/core/org/pb"
	"github.com/erda-project/erda/apistructs"
	"github.com/erda-project/erda/internal/core/org"
	"github.com/erda-project/erda/internal/tools/orchestrator/conf"
	"github.com/erda-project/erda/internal/tools/orchestrator/dbclient"
	"github.com/erda-project/erda/pkg/common/apis"
	"github.com/erda-project/erda/pkg/discover"
	"github.com/erda-project/erda/pkg/http/httputil"
	"github.com/erda-project/erda/pkg/parser/diceyml"
)

type SourcecovAddonManagementDeps interface {
	GetProjectNamespaceInfo(projectID uint64) (*apistructs.ProjectNameSpaceInfo, error)
	GetOrg(idOrName interface{}) (*apistructs.OrgDTO, error)
	GetOAuth2Token(req apistructs.OAuth2TokenGetRequest) (*apistructs.OAuth2Token, error)
}

type SourcecovAddonManagement struct {
	bdl SourcecovAddonManagementDeps
	org org.ClientInterface
}

func (sam *SourcecovAddonManagement) BuildSourceCovServiceItem(
	params *apistructs.AddonHandlerCreateItem,
	addonIns *dbclient.AddonInstance,
	addonSpec *apistructs.AddonExtension,
	addonDice *diceyml.Object,
	_ *apistructs.ClusterInfoData) (err error) {
	var (
		projectID   int64
		orgInfo     *orgpb.Org
		projectInfo *apistructs.ProjectNameSpaceInfo
		token       string
	)

	projectID, err = strconv.ParseInt(addonIns.ProjectID, 10, 64)
	if err != nil {
		err = errors.Wrapf(err, "failed to parse project id to int %s", addonIns.ProjectID)
		return
	}

	projectInfo, err = sam.bdl.GetProjectNamespaceInfo(uint64(projectID))
	if err != nil {
		return
	}

	orgResp, err := sam.org.GetOrg(apis.WithInternalClientContext(context.Background(), discover.SvcScheduler), &orgpb.GetOrgRequest{
		IdOrName: addonIns.OrgID,
	})
	if err != nil {
		return
	}
	orgInfo = orgResp.Data

	if token, err = sam.getSourcecovToken(addonIns.OrgID); err != nil {
		return
	}

	addonDeployPlan := addonSpec.Plan[params.Plan]

	for _, service := range addonDice.Services {
		if service.Envs == nil {
			service.Envs = make(map[string]string)
		}

		service.Envs["PROJECT_ID"] = addonIns.ProjectID
		service.Envs["WORKSPACE"] = addonIns.Workspace
		service.Envs["PROJECT_NS"] = projectInfo.Namespaces[addonIns.Workspace]
		service.Envs["ORG_NAME"] = orgInfo.Name
		service.Envs["CENTER_HOST"] = os.Getenv("OPENAPI_PUBLIC_URL")
		service.Envs["CENTER_TOKEN"] = token
		service.Resources = diceyml.Resources{
			CPU: addonDeployPlan.CPU,
			Mem: addonDeployPlan.Mem,

			MaxCPU: addonDeployPlan.MaxCPU,
			MaxMem: addonDeployPlan.MaxMem,
		}

		if service.Labels == nil {
			service.Labels = make(map[string]string)
		}

		SetlabelsFromOptions(params.Options, service.Labels)

		//  主要目的是传递 卷配置信息以及标签给后端 sourcecov-agent 对象，本身不会创建卷
		vol01 := SetAddonVolumes(params.Options, "/for-agent", false)
		service.Volumes = diceyml.Volumes{vol01}
	}

	return nil
}

func (sam *SourcecovAddonManagement) getSourcecovToken(orgID string) (token string, err error) {
	resp, err := sam.bdl.GetOAuth2Token(apistructs.OAuth2TokenGetRequest{
		ClientID:     conf.TokenClientID(),
		ClientSecret: conf.TokenClientSecret(),
		Payload: apistructs.OAuth2TokenPayload{
			AccessTokenExpiredIn: "0",
			AccessibleAPIs: []apistructs.AccessibleAPI{{
				Path:   "/api/code-coverage/actions/end-callBack",
				Method: "POST",
				Schema: "http",
			}, {
				Path:   "/api/code-coverage/actions/status",
				Method: "GET",
				Schema: "http",
			}, {
				Path:   "/api/code-coverage/actions/report-callBack",
				Method: "POST",
				Schema: "http",
			}, {
				Path:   "/api/code-coverage/actions/ready-callBack",
				Method: "POST",
				Schema: "http",
			}, {
				Path:   "/api/files",
				Method: "POST",
				Schema: "http",
			}},

			Metadata: map[string]string{
				httputil.InternalHeader: "orchestrator",
				httputil.OrgHeader:      orgID,
			},
		},
	})

	if err != nil {
		return "", err
	}

	return resp.AccessToken, nil
}

// revokeSourcecovToken revokes the access token held by a deployed sourcecov
// addon. The token is only stored in the addon environment, so it is read back
// from the service group before the addon is removed. Tokens issued by the
// current signing key are not affected, only the compatibility whitelist entry
// of legacy tokens is dropped.
func (a *Addon) revokeSourcecovToken(addonInstance *dbclient.AddonInstance) {
	if addonInstance.Namespace == "" || addonInstance.ScheduleName == "" {
		return
	}
	ctx := transport.WithHeader(context.Background(), metadata.New(map[string]string{httputil.InternalHeader: "cmp"}))
	sg, err := a.serviceGroupImpl.Info(ctx, addonInstance.Namespace, addonInstance.ScheduleName)
	if err != nil {
		// Nothing is deployed yet (first create) or the instance is already gone.
		logrus.Debugf("skip revoking the sourcecov token of addon %s, no service group to inspect: %v", addonInstance.ID, err)
		return
	}
	for _, service := range sg.Services {
		token := service.Env["CENTER_TOKEN"]
		if token == "" {
			continue
		}
		if _, err := a.bdl.InvalidateOAuth2Token(apistructs.OAuth2TokenInvalidateRequest{AccessToken: token}); err != nil {
			logrus.Errorf("failed to revoke the sourcecov token of addon %s: %v", addonInstance.ID, err)
		}
		if err := a.db.DeleteTokenCompat(token); err != nil {
			logrus.Errorf("failed to remove the legacy sourcecov token of addon %s from the whitelist: %v", addonInstance.ID, err)
		}
	}
}

func (sam *SourcecovAddonManagement) DeployStatus(ins *dbclient.AddonInstance, group *apistructs.ServiceGroup) (map[string]string, error) {
	return map[string]string{
		"SOURCECOV_ENABLED": "true",
		"OPEN_JACOCO_AGENT": "true",
	}, nil
}
