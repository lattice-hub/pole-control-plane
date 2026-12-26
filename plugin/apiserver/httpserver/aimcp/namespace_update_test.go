package aimcp

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"

	apimodel "github.com/pole-io/specification/source/go/api/v1/model"

	api "github.com/pole-io/pole-server/pkg/common/api/v1"
	"github.com/pole-io/pole-server/pkg/namespace"
)

type updateNamespaceServer struct {
	namespace.NamespaceOperateServer
	updates int
	deletes int
	reqs    []*apimodel.Namespace
	ctx     context.Context
	rsp     *apimodel.BatchWriteResponse
}

func (s *updateNamespaceServer) UpdateNamespaces(ctx context.Context, reqs []*apimodel.Namespace) *apimodel.BatchWriteResponse {
	s.updates++
	s.reqs = reqs
	s.ctx = ctx
	return s.rsp
}

func (s *updateNamespaceServer) DeleteNamespaces(context.Context, []*apimodel.Namespace) *apimodel.BatchWriteResponse {
	s.deletes++
	return nil
}

func callUpdateNamespaces(t *testing.T, ctx context.Context, backend *updateNamespaceServer, args string) (bool, string) {
	t.Helper()
	s := server.NewMCPServer("test", "1")
	(&HTTPServer{namespaceServer: backend}).addToolUpdateNamespaces(s)
	message := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"update_namespaces","arguments":%s}}`, args)
	response := s.HandleMessage(ctx, json.RawMessage(message))
	data, err := json.Marshal(response)
	require.NoError(t, err)
	var result struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
	}
	require.NoError(t, json.Unmarshal(data, &result))
	require.Empty(t, result.Error, string(data))
	require.Len(t, result.Result.Content, 1, string(data))
	return result.Result.IsError, result.Result.Content[0].Text
}

func TestUpdateNamespacesMCPCall(t *testing.T) {
	type contextKey struct{}
	ctx := context.WithValue(context.Background(), contextKey{}, "caller")
	backend := &updateNamespaceServer{rsp: api.NewBatchWriteResponse(apimodel.Code_ExecuteSuccess)}
	isError, _ := callUpdateNamespaces(t, ctx, backend, `{"namespaces":[{"name":"alpha","comment":"updated","owners":"dev","metadata":{"team":"infra"}},{"name":"beta","comment":"","owners":"","metadata":{}}]}`)
	require.False(t, isError)
	require.Equal(t, 1, backend.updates)
	require.Zero(t, backend.deletes)
	require.Equal(t, "caller", backend.ctx.Value(contextKey{}))
	require.Len(t, backend.reqs, 2)
	require.Equal(t, "alpha", backend.reqs[0].GetName())
	require.Equal(t, "updated", backend.reqs[0].GetComment())
	require.Equal(t, "dev", backend.reqs[0].GetOwners())
	require.Equal(t, map[string]string{"team": "infra"}, backend.reqs[0].GetMetadata())
	require.Equal(t, "beta", backend.reqs[1].GetName())
}

func TestUpdateNamespacesMCPRejectsInvalidInput(t *testing.T) {
	for _, args := range []string{
		`null`, `{}`, `{"namespaces":null}`, `{"namespaces":[]}`,
		`{"namespaces":{}}`, `{"namespaces":[null]}`,
		`{"namespaces":[{"name":"alpha"},null]}`, `{"namespaces":[1]}`,
		`{"namespaces":[{"name":123}]}`,
		`{"namespaces":[{"name":"alpha","comment":"changed"}]}`,
		`{"namespaces":[{"name":"","comment":"x","owners":"dev","metadata":{}}]}`,
		`{"namespaces":[{"name":"alpha","comment":"x","owners":"dev","metadata":null}]}`,
		`{"namespaces":[{"name":"alpha","comment":"x","owners":"dev","metadata":{"team":1}}]}`,
		`{"namespaces":[{"name":"alpha","comment":"x","owners":"dev","metadata":{},"other":1}]}`,
		`{"namespaces":[{"name":"alpha","comment":"x","owners":"dev","metadata":{}},{"name":"beta"}]}`,
	} {
		t.Run(args, func(t *testing.T) {
			backend := &updateNamespaceServer{}
			isError, _ := callUpdateNamespaces(t, context.Background(), backend, args)
			require.True(t, isError)
			require.Zero(t, backend.updates)
			require.Zero(t, backend.deletes)
		})
	}
}

func TestUpdateNamespacesMCPReturnsBusinessError(t *testing.T) {
	backend := &updateNamespaceServer{rsp: api.NewBatchWriteResponseWithMsg(apimodel.Code_InvalidParameter, "update rejected")}
	isError, message := callUpdateNamespaces(t, context.Background(), backend, `{"namespaces":[{"name":"alpha","owners":"dev","comment":"test","metadata":{}}]}`)
	require.True(t, isError)
	require.Contains(t, message, "update rejected")
	require.Equal(t, 1, backend.updates)
	require.Zero(t, backend.deletes)
}

func TestUpdateNamespacesSchema(t *testing.T) {
	h := &HTTPServer{mcpSvr: server.NewMCPServer("test", "1")}
	h.addToolUpdateNamespaces(h.mcpSvr)
	tools, err := h.SnapshotTools(t.Context())
	require.NoError(t, err)
	require.Len(t, tools, 1)
	var schema struct {
		Required   []string `json:"required"`
		Properties struct {
			Namespaces struct {
				Items struct {
					Required   []string       `json:"required"`
					Properties map[string]any `json:"properties"`
				} `json:"items"`
			} `json:"namespaces"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal([]byte(tools[0].GetInputSchema()), &schema))
	require.Equal(t, []string{"namespaces"}, schema.Required)
	items := schema.Properties.Namespaces.Items
	require.ElementsMatch(t, []string{"name", "owners", "comment", "metadata"}, items.Required)
	for _, field := range items.Required {
		require.Contains(t, items.Properties, field)
	}
}
