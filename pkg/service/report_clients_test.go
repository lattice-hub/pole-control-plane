package service

import (
	"context"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"

	apimodel "github.com/pole-io/specification/source/go/api/v1/model"
	apiservice "github.com/pole-io/specification/source/go/api/v1/service_manage"

	"github.com/pole-io/pole-server/apis/pkg/types"
	cachemock "github.com/pole-io/pole-server/pkg/cache/mock"
)

func TestReportClientsQuery(t *testing.T) {
	ctrl := gomock.NewController(t)
	caches := cachemock.NewMockCacheManager(ctrl)
	clients := cachemock.NewMockClientCache(ctrl)
	s := &Server{caches: caches}
	ctx := context.Background()
	for _, q := range []map[string]string{{"unknown": "v"}, {"offset": "-1"}, {"limit": "bad"}} {
		require.Equal(t, uint32(apimodel.Code_InvalidParameter), s.GetReportClients(ctx, q).GetCode())
	}
	caches.EXPECT().Client().Return(clients).Times(2)
	clients.EXPECT().GetClientsByFilter(map[string]string{}, uint32(0), uint32(100)).
		Return(uint32(0), nil, nil)
	empty := s.GetReportClients(ctx, nil)
	require.Equal(t, uint32(apimodel.Code_ExecuteSuccess), empty.GetCode())
	require.Empty(t, empty.GetData())
	client := types.Store2Client(&types.ClientStore{ID: "a", Type: "SDK", Host: "192.0.2.1"})
	clients.EXPECT().GetClientsByFilter(map[string]string{"id": "a"}, uint32(0), uint32(100)).
		Return(uint32(1), []*types.Client{client}, nil)
	q := map[string]string{"id": "a", "offset": "0", "limit": "1000"}
	result := s.GetReportClients(ctx, q)
	require.Equal(t, uint32(apimodel.Code_ExecuteSuccess), result.GetCode())
	require.Equal(t, "1000", q["limit"])
	require.Equal(t, uint32(1), result.GetAmount())
	require.Equal(t, uint32(1), result.GetSize())
	require.Len(t, result.GetData(), 1)
	var item apiservice.Client
	require.NoError(t, result.Data[0].UnmarshalTo(&item))
	require.Equal(t, "a", item.GetId())
	require.Equal(t, "192.0.2.1", item.GetHost())
}

func TestReportClientsCacheUnavailable(t *testing.T) {
	s := &Server{}
	require.Equal(t, uint32(apimodel.Code_ClientAPINotOpen), s.GetReportClients(context.Background(), nil).GetCode())
}

func TestReportClientsStatsStayImmutable(t *testing.T) {
	a := &apiservice.StatInfo{Target: "a", Port: 9000}
	b := &apiservice.StatInfo{Target: "b", Port: 9001}
	cached := &apiservice.Client{Stat: []*apiservice.StatInfo{b, a, a}}
	reported := &apiservice.Client{Stat: []*apiservice.StatInfo{a, b, a}}
	require.True(t, ClientEquals(cached, reported))
	require.Same(t, b, cached.Stat[0])
	require.Same(t, b, reported.Stat[1])
	reported.Stat[0] = b
	require.False(t, ClientEquals(cached, reported))
}
