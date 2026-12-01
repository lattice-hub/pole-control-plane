package config

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/require"

	apimodel "github.com/pole-io/specification/source/go/api/v1/model"

	"github.com/pole-io/pole-server/apis/store"
	"github.com/pole-io/pole-server/pkg/config/unified"
)

type configGroupHTTPStore struct {
	store.UnifiedConfigStore
	group *store.ConfigGroup
}

func (s *configGroupHTTPStore) ListConfigGroups(_ context.Context, environment, _ string, _ int) ([]store.ConfigGroup, error) {
	if environment == "ui-audit-six" && s.group != nil {
		return []store.ConfigGroup{*s.group}, nil
	}
	return nil, nil
}

func (s *configGroupHTTPStore) ReadConfigGroup(context.Context, string) (*store.ConfigGroup, error) {
	return s.group, nil
}

func (s *configGroupHTTPStore) SaveConfigGroup(_ context.Context, group store.ConfigGroup, _ string) (*store.ConfigGroup, error) {
	group.Revision = "dcc7eb2f-be6b-4291-81fe-988aac98ece9"
	s.group = &group
	return s.group, nil
}

func (s *configGroupHTTPStore) DeleteConfigGroup(context.Context, string, string) error {
	s.group = nil
	return nil
}

func TestConfigGroupHTTPAuthorizationAndJSON(t *testing.T) {
	repository := &configGroupHTTPStore{}
	core, err := unified.New(repository, sixMatchAuthorizer{})
	require.NoError(t, err)
	container := restful.NewContainer()
	container.Add((&HTTPServer{unifiedService: core}).GetUnifiedAccessServer(true, nil))

	const name = "app"
	forbidden := unifiedTestPOST(container, "group-save", []byte(`{"group":{"name":"app","environments":["ui-audit-six","prod"]}}`))
	require.Equal(t, http.StatusForbidden, forbidden.Code)
	require.Nil(t, repository.group)

	saved := unifiedTestPOST(container, "group-save", []byte(`{"group":{"name":"app","description":"App","environments":["ui-audit-six"]}}`))
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	var response struct {
		Code uint32            `json:"code"`
		Data store.ConfigGroup `json:"data"`
	}
	require.NoError(t, json.Unmarshal(saved.Body.Bytes(), &response))
	require.Equal(t, uint32(apimodel.Code_ExecuteSuccess), response.Code)
	require.Equal(t, name, response.Data.Name)
	require.Equal(t, []string{"ui-audit-six"}, response.Data.Environments)
	require.NotEmpty(t, response.Data.Revision)

	list := unifiedTestPOST(container, "groups", []byte(`{"environment":"ui-audit-six"}`))
	require.Equal(t, http.StatusOK, list.Code)
	var listing struct {
		Data unified.ConfigGroupList `json:"data"`
	}
	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &listing))
	require.Equal(t, []store.ConfigGroup{response.Data}, listing.Data.Items)
	require.Equal(t, http.StatusForbidden, unifiedTestPOST(container, "groups", []byte(`{"environment":"prod"}`)).Code)

	// Editing or deleting a group requires Manage on the existing scope as well.
	repository.group.Environments = []string{"ui-audit-six", "prod"}
	revision := response.Data.Revision
	edit := unifiedTestPOST(container, "group-save", []byte(`{"group":{"name":"app","environments":["ui-audit-six"]},"expectedRevision":"`+revision+`"}`))
	require.Equal(t, http.StatusForbidden, edit.Code)
	remove := []byte(`{"name":"app","environment":"ui-audit-six","expectedRevision":"` + revision + `"}`)
	require.Equal(t, http.StatusForbidden, unifiedTestPOST(container, "group-delete", remove).Code)
	repository.group.Environments = []string{"ui-audit-six"}
	require.Equal(t, http.StatusOK, unifiedTestPOST(container, "group-delete", remove).Code)
	require.Nil(t, repository.group)
	require.Equal(t, http.StatusConflict, unifiedTestPOST(container, "group-delete", remove).Code)
}
