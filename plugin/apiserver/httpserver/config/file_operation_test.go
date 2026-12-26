package config

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/emicklei/go-restful/v3"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	configv1 "github.com/pole-io/specification/source/go/api/v1/config"
	apimodel "github.com/pole-io/specification/source/go/api/v1/model"

	"github.com/pole-io/pole-server/apis/store"
	"github.com/pole-io/pole-server/pkg/config/unified"
)

type operationHTTPAuth struct {
	calls []unified.Action
}

func (a *operationHTTPAuth) Authorize(_ context.Context, key *configv1.ConfigKey, action unified.Action) (string, error) {
	a.calls = append(a.calls, action)
	if key.Environment != "dev" {
		return "", unified.ErrAccessDenied
	}
	return "verified", nil
}

type operationHTTPLegacyStore struct {
	store.UnifiedConfigStore
	pages   map[string]*configv1.ConfigFileList
	calls   int
	request *configv1.ListConfigFilesRequest
	err     error
}

func (s *operationHTTPLegacyStore) ReadConfigFileTemplate(context.Context, *configv1.ConfigFileKey) (*configv1.ConfigFileTemplate, error) {
	return nil, nil
}

func (s *operationHTTPLegacyStore) SaveConfigFileTemplate(context.Context, *configv1.ConfigFileTemplate, uint64) (*configv1.ConfigFileTemplate, error) {
	return nil, nil
}

func (s *operationHTTPLegacyStore) ListConfigFiles(_ context.Context, request *configv1.ListConfigFilesRequest) (*configv1.ConfigFileList, error) {
	s.calls++
	s.request = proto.Clone(request).(*configv1.ListConfigFilesRequest)
	return s.pages[request.GetPageToken()], s.err
}

type operationHTTPStore struct {
	*operationHTTPLegacyStore
	operations map[string][]*store.ConfigOperation
	calls      int
	request    *configv1.ListConfigFilesRequest
	err        error
}

func (s *operationHTTPStore) ListConfigFilesWithOperations(_ context.Context, request *configv1.ListConfigFilesRequest) (*store.ConfigFilePage, error) {
	s.calls++
	s.request = proto.Clone(request).(*configv1.ListConfigFilesRequest)
	if s.err != nil {
		return nil, s.err
	}
	return &store.ConfigFilePage{List: s.pages[request.GetPageToken()], Operations: s.operations[request.GetPageToken()]}, nil
}

func operationHTTPContainer(t *testing.T, repository store.UnifiedConfigStore, auth *operationHTTPAuth) *restful.Container {
	t.Helper()
	service, err := unified.New(repository, auth)
	if err != nil {
		t.Fatal(err)
	}
	container := restful.NewContainer()
	container.Add((&HTTPServer{unifiedService: service}).GetUnifiedAccessServer(true, nil))
	return container
}

func TestConfigFilesOperationHTTPPaginationAndLegacyEnvelope(t *testing.T) {
	pages := map[string]*configv1.ConfigFileList{
		"": {Items: []*configv1.ConfigFileSummary{
			{Key: &configv1.ConfigFileKey{Group: "group", Name: "first"}, Environment: "dev", Description: "first file", HasSharedTemplate: true, HasDraft: true, HasActiveRelease: true, Offline: true, DraftRevision: 18446744073709551615},
			{Key: &configv1.ConfigFileKey{Group: "group", Name: "old"}, Environment: "dev"},
		}, NextPageToken: "next"},
		"next": {Items: []*configv1.ConfigFileSummary{{Key: &configv1.ConfigFileKey{Group: "group", Name: "third"}, Environment: "dev"}}},
	}
	base := &operationHTTPLegacyStore{pages: pages}
	repository := &operationHTTPStore{operationHTTPLegacyStore: base, operations: map[string][]*store.ConfigOperation{
		"":     {{Actor: "user-7", At: "2026-12-27T01:02:03.123456789Z", Kind: "save"}, nil},
		"next": {{Actor: "user-8", At: "2026-12-27T01:02:04Z", Kind: "publish"}},
	}}
	auth := &operationHTTPAuth{}
	container := operationHTTPContainer(t, repository, auth)
	body := []byte(`{"environment":"dev","group":"group","query":"query","pageSize":2}`)
	response := unifiedTestPOST(container, "files?includeOperation=true", body)
	if response.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", response.Code, response.Body)
	}
	var envelope struct {
		Code uint32 `json:"code"`
		Data struct {
			Items []map[string]any `json:"items"`
			Next  string           `json:"nextPageToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != uint32(apimodel.Code_ExecuteSuccess) || len(envelope.Data.Items) != 2 || envelope.Data.Next != "next" {
		t.Fatalf("invalid directory: %s", response.Body)
	}
	item := envelope.Data.Items[0]
	key, keyOK := item["key"].(map[string]any)
	operation, opOK := item["lastOperation"].(map[string]any)
	if !keyOK || key["group"] != "group" || key["name"] != "first" || item["environment"] != "dev" || item["description"] != "first file" || item["hasSharedTemplate"] != true || item["hasDraft"] != true || item["hasActiveRelease"] != true || item["offline"] != true || item["draftRevision"] != "18446744073709551615" {
		t.Fatalf("invalid item: %v", item)
	}
	if !opOK || operation["actor"] != "user-7" || operation["at"] != "2026-12-27T01:02:03.123456789Z" || operation["kind"] != "save" {
		t.Fatalf("operation lost precision or identity: %v", item)
	}
	if _, exists := envelope.Data.Items[1]["lastOperation"]; exists {
		t.Fatalf("missing operation must remain absent: %v", envelope.Data.Items[1])
	}
	var raw map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, exists := raw["data"].(map[string]any)["@type"]; exists {
		t.Fatalf("operation envelope must be ordinary JSON: %s", response.Body)
	}
	if repository.calls != 1 || base.calls != 0 || !proto.Equal(repository.request, &configv1.ListConfigFilesRequest{Environment: "dev", Group: "group", Query: "query", PageSize: 2}) {
		t.Fatalf("operation request mismatch: %v", repository.request)
	}

	response = unifiedTestPOST(container, "files?includeOperation=true", []byte(`{"environment":"dev","group":"group","query":"query","pageSize":2,"pageToken":"next"}`))
	if response.Code != http.StatusOK || repository.request.GetPageToken() != "next" {
		t.Fatalf("second page: HTTP %d %s", response.Code, response.Body)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || len(envelope.Data.Items) != 1 || envelope.Data.Items[0]["key"].(map[string]any)["name"] != "third" {
		t.Fatalf("second page missing: %s, %v", response.Body, err)
	}

	response = unifiedTestPOST(container, "files", body)
	var legacy apimodel.Response
	if response.Code != http.StatusOK || protojson.Unmarshal(response.Body.Bytes(), &legacy) != nil {
		t.Fatalf("legacy response is not strict protobuf JSON: HTTP %d %s", response.Code, response.Body)
	}
	var list configv1.ConfigFileList
	if legacy.GetData() == nil || legacy.GetData().UnmarshalTo(&list) != nil || !proto.Equal(&list, pages[""]) || base.calls != 1 {
		t.Fatalf("legacy response changed: %s", response.Body)
	}
	for _, action := range auth.calls {
		if action != unified.ActionInspect {
			t.Fatalf("unexpected authorization action: %s", action)
		}
	}
}

func TestConfigFilesOperationHTTPFallbackAndFailures(t *testing.T) {
	list := &configv1.ConfigFileList{Items: []*configv1.ConfigFileSummary{{Key: &configv1.ConfigFileKey{Group: "group", Name: "old"}, Environment: "dev"}}}
	base := &operationHTTPLegacyStore{pages: map[string]*configv1.ConfigFileList{"": list}}
	auth := &operationHTTPAuth{}
	container := operationHTTPContainer(t, base, auth)
	response := unifiedTestPOST(container, "files?includeOperation=true", []byte(`{"environment":"dev","group":"group"}`))
	var result struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil || len(result.Data.Items) != 1 || base.calls != 1 {
		t.Fatalf("fallback failed: HTTP %d %s", response.Code, response.Body)
	}
	if _, exists := result.Data.Items[0]["lastOperation"]; exists {
		t.Fatalf("fallback invented operation: %s", response.Body)
	}

	repository := &operationHTTPStore{operationHTTPLegacyStore: base}
	container = operationHTTPContainer(t, repository, auth)
	for _, test := range []struct {
		name, body string
		status     int
	}{
		{"denied", `{"environment":"prod","group":"group"}`, http.StatusForbidden},
		{"invalid page size", `{"environment":"dev","group":"group","pageSize":101}`, http.StatusBadRequest},
		{"invalid query", `{"environment":"dev","group":"group","query":"bad\nquery"}`, http.StatusBadRequest},
		{"unknown field", `{"environment":"dev","unknown":true}`, http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := unifiedTestPOST(container, "files?includeOperation=true", []byte(test.body))
			if response.Code != test.status || repository.calls != 0 {
				t.Fatalf("HTTP %d, storage calls %d: %s", response.Code, repository.calls, response.Body)
			}
		})
	}
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{"invalid cursor", store.ErrUnifiedConfigCursorInvalid, http.StatusBadRequest},
		{"storage failure", errors.New("private database detail"), http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			repository.err = test.err
			response := unifiedTestPOST(container, "files?includeOperation=true", []byte(`{"environment":"dev"}`))
			if response.Code != test.status {
				t.Fatalf("HTTP %d: %s", response.Code, response.Body)
			}
		})
	}
	repository.err = nil
	repository.operations = map[string][]*store.ConfigOperation{"": {{}, {}}}
	response = unifiedTestPOST(container, "files?includeOperation=true", []byte(`{"environment":"dev"}`))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("misaligned operations returned HTTP %d: %s", response.Code, response.Body)
	}
}

func TestConfigGroupsHTTPReturnsCommittedOperation(t *testing.T) {
	repository := &configGroupHTTPStore{group: &store.ConfigGroup{
		Name: "group", Environments: []string{"ui-audit-six"}, Revision: "3c5688b7-29dd-4d75-8997-5041d8d82c60",
		LastOperation: &store.ConfigOperation{Actor: "user-7", At: "2026-12-27T01:02:03.123456789Z", Kind: "save"},
	}}
	service, err := unified.New(repository, sixMatchAuthorizer{})
	if err != nil {
		t.Fatal(err)
	}
	container := restful.NewContainer()
	container.Add((&HTTPServer{unifiedService: service}).GetUnifiedAccessServer(true, nil))
	response := unifiedTestPOST(container, "groups", []byte(`{"environment":"ui-audit-six"}`))
	var envelope struct {
		Code uint32 `json:"code"`
		Data struct {
			Items []store.ConfigGroup `json:"items"`
		} `json:"data"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &envelope) != nil || envelope.Code != uint32(apimodel.Code_ExecuteSuccess) || len(envelope.Data.Items) != 1 {
		t.Fatalf("group response: HTTP %d %s", response.Code, response.Body)
	}
	got := envelope.Data.Items[0].LastOperation
	if got == nil || got.Actor != "user-7" || got.At != "2026-12-27T01:02:03.123456789Z" || got.Kind != "save" {
		t.Fatalf("group operation changed: %+v", got)
	}
	repository.group.LastOperation = nil
	response = unifiedTestPOST(container, "groups", []byte(`{"environment":"ui-audit-six"}`))
	var raw struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &raw) != nil || len(raw.Data.Items) != 1 {
		t.Fatalf("group without operation: HTTP %d %s", response.Code, response.Body)
	}
	if _, exists := raw.Data.Items[0]["lastOperation"]; exists {
		t.Fatalf("missing group operation must remain absent: %s", response.Body)
	}
	response = unifiedTestPOST(container, "groups", []byte(`{"environment":"prod"}`))
	if response.Code != http.StatusForbidden {
		t.Fatalf("unauthorized groups: HTTP %d %s", response.Code, response.Body)
	}
}
