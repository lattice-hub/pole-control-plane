package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/anypb"

	apimodel "github.com/pole-io/specification/source/go/api/v1/model"
	apiservice "github.com/pole-io/specification/source/go/api/v1/service_manage"

	"github.com/pole-io/pole-server/apis/pkg/types"
	api "github.com/pole-io/pole-server/pkg/common/api/v1"
	"github.com/pole-io/pole-server/pkg/service"
)

type reportClientsServer struct {
	service.DiscoverServer
	query  map[string]string
	token  any
	result *apimodel.BatchQueryResponse
}

func (s *reportClientsServer) GetReportClients(ctx context.Context, query map[string]string) *apimodel.BatchQueryResponse {
	s.token = ctx.Value(types.ContextAuthTokenKey)
	s.query = query
	return s.result
}

func TestReportClientsHTTP(t *testing.T) {
	backend := &reportClientsServer{}
	h := &HTTPServer{namingServer: backend}
	routes := restful.NewContainer()
	routes.Add(h.GetCoreV1ConsoleAccessServer(nil))
	routes.Add(h.GetAdminAccessServer())
	entry, err := anypb.New(&apiservice.Client{
		Id: "sdk-a", Host: "192.0.2.1", Type: apiservice.Client_SDK, Version: "v1",
		Stat: []*apiservice.StatInfo{{Target: "prometheus", Port: 9090}},
	})
	require.NoError(t, err)
	for _, path := range []string{"/core/v1/clients", "/admin/v1/report/clients"} {
		t.Run(path, func(t *testing.T) {
			request := func(q string, result *apimodel.BatchQueryResponse) *httptest.ResponseRecorder {
				backend.result = result
				req := httptest.NewRequest(http.MethodGet, path+q, nil)
				req.Header.Set("Authorization", "test-user")
				out := httptest.NewRecorder()
				routes.ServeHTTP(out, req)
				return out
			}
			populated := api.NewBatchQueryResponse(apimodel.Code_ExecuteSuccess)
			populated.Amount, populated.Size, populated.Data = 3, 1, []*anypb.Any{entry}
			res := request("?version=v1&offset=1&limit=1", populated)
			require.Equal(t, http.StatusOK, res.Code)
			require.Equal(t, restful.MIME_JSON, res.Result().Header.Get("Content-Type"))
			require.Equal(t, "test-user", backend.token)
			require.Equal(t, map[string]string{"version": "v1", "offset": "1", "limit": "1"}, backend.query)
			var body struct {
				Code, Amount, Size int
				Data               []struct {
					Id, Host, Type, Version string
					Stat                    []struct {
						Target string
						Port   int
					}
				}
			}
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body))
			require.Equal(t, 200000, body.Code)
			require.Equal(t, 3, body.Amount)
			require.Equal(t, 1, body.Size)
			require.Len(t, body.Data, 1)
			item := body.Data[0]
			require.Equal(t, "sdk-a", item.Id)
			require.Equal(t, "192.0.2.1", item.Host)
			require.Equal(t, "SDK", item.Type)
			require.Equal(t, "v1", item.Version)
			require.Len(t, item.Stat, 1)
			require.Equal(t, 9090, item.Stat[0].Port)
			empty := request("", api.NewBatchQueryResponse(apimodel.Code_ExecuteSuccess))
			require.Equal(t, http.StatusOK, empty.Code)
			require.NoError(t, json.Unmarshal(empty.Body.Bytes(), &body))
			require.Zero(t, body.Amount)
			require.Zero(t, body.Size)
			require.NotNil(t, body.Data)
			require.Empty(t, body.Data)
			invalid := request("?limit=abc", api.NewBatchQueryResponse(apimodel.Code_InvalidParameter))
			require.Equal(t, http.StatusBadRequest, invalid.Code)
			require.Equal(t, restful.MIME_JSON, invalid.Result().Header.Get("Content-Type"))
		})
	}
}
