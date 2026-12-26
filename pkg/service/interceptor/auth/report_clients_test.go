package service_auth

import (
	"context"
	"maps"
	"testing"

	"github.com/stretchr/testify/require"

	apimodel "github.com/pole-io/specification/source/go/api/v1/model"

	authapi "github.com/pole-io/pole-server/apis/access_control/auth"
	"github.com/pole-io/pole-server/apis/pkg/types"
	authtypes "github.com/pole-io/pole-server/apis/pkg/types/auth"
	api "github.com/pole-io/pole-server/pkg/common/api/v1"
	serviceapi "github.com/pole-io/pole-server/pkg/service"
)

type reportClientsContextKey string

type reportClientsAuthCheckerStub struct {
	authapi.AuthChecker
	allowed     bool
	err         error
	calls       int
	context     *authtypes.AcquireContext
	originalCtx context.Context
}

func (s *reportClientsAuthCheckerStub) CheckConsolePermission(ctx *authtypes.AcquireContext) (bool, error) {
	s.calls++
	s.context = ctx
	s.originalCtx = ctx.GetRequestContext()
	ctx.SetRequestContext(context.WithValue(ctx.GetRequestContext(), reportClientsContextKey("authenticated"), "operator"))
	return s.allowed, s.err
}

type reportClientsPolicyStub struct {
	authapi.StrategyServer
	checker authapi.AuthChecker
}

func (s *reportClientsPolicyStub) GetAuthChecker() authapi.AuthChecker {
	return s.checker
}

type reportClientsServerStub struct {
	serviceapi.DiscoverServer
	calls    int
	ctx      context.Context
	query    map[string]string
	response *apimodel.BatchQueryResponse
}

func (s *reportClientsServerStub) GetReportClients(ctx context.Context, query map[string]string) *apimodel.BatchQueryResponse {
	s.calls++
	s.ctx = ctx
	s.query = query
	return s.response
}

func TestGetReportClientsChecksMaintainReadPermission(t *testing.T) {
	cases := []struct {
		name      string
		allowed   bool
		err       error
		wantCode  apimodel.Code
		wantCalls int
	}{
		{name: "allowed", allowed: true, wantCode: apimodel.Code_ExecuteSuccess, wantCalls: 1},
		{name: "rejected", err: authtypes.ErrorTokenInvalid, wantCode: apimodel.Code_TokenNotExisted},
		{name: "denied without error", wantCode: apimodel.Code_NotAllowedAccess},
		{name: "error takes precedence over allow", allowed: true, err: authtypes.ErrorTokenDisabled, wantCode: apimodel.Code_TokenDisabled},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checker := &reportClientsAuthCheckerStub{allowed: tc.allowed, err: tc.err}
			next := &reportClientsServerStub{response: api.NewBatchQueryResponse(apimodel.Code_ExecuteSuccess)}
			server := &Server{nextSvr: next, policySvr: &reportClientsPolicyStub{checker: checker}}
			ctx := context.WithValue(context.Background(), reportClientsContextKey("request"), "request-id")
			query := map[string]string{"type": "SDK", "host": "127.0.0.1", "offset": "2", "limit": "10"}
			wantQuery := maps.Clone(query)

			result := server.GetReportClients(ctx, query)

			require.NotNil(t, result)
			require.Equal(t, uint32(tc.wantCode), result.GetCode())
			require.Equal(t, 1, checker.calls)
			require.Equal(t, "request-id", checker.originalCtx.Value(reportClientsContextKey("request")))
			require.Equal(t, authtypes.MaintainModule, checker.context.GetModule())
			require.Equal(t, authtypes.Read, checker.context.GetOperation())
			require.Equal(t, []authtypes.ServerFunctionName{authtypes.DescribeServerClients}, checker.context.GetMethods())
			require.True(t, checker.context.IsFromConsole())
			require.Equal(t, tc.wantCalls, next.calls)
			require.Equal(t, wantQuery, query)
			if tc.wantCalls > 0 {
				require.Same(t, next.response, result)
				require.Equal(t, wantQuery, next.query)
				require.Equal(t, "request-id", next.ctx.Value(reportClientsContextKey("request")))
				require.Equal(t, "operator", next.ctx.Value(reportClientsContextKey("authenticated")))
				require.Same(t, checker.context, next.ctx.Value(types.ContextAuthContextKey))
			}
		})
	}
}
