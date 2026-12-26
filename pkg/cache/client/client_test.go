package cache_client

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pole-io/pole-server/apis/pkg/types"
)

func TestReportClientsPaging(t *testing.T) {
	cache := NewClientCache(nil, nil).(*clientCache)
	for id, modified := range map[string]int64{"b": 10, "a": 10, "c": 20} {
		cache.storeClient(id, types.Store2Client(&types.ClientStore{
			ID: id, Type: "SDK", Version: "v1", Host: "192.0.2.1", ModifyTime: modified,
		}))
	}
	cache.storeClient("other", types.Store2Client(&types.ClientStore{ID: "other", Version: "v2"}))
	filters := map[string]string{"host": "192.0.2.1", "type": "SDK", "version": "v1"}
	for offset, id := range []string{"c", "a", "b"} {
		total, page, err := cache.GetClientsByFilter(filters, uint32(offset), 1)
		require.NoError(t, err)
		require.Equal(t, uint32(3), total)
		require.Len(t, page, 1)
		require.Equal(t, id, page[0].Proto().GetId())
	}
	total, page, err := cache.GetClientsByFilter(filters, 3, 1)
	require.NoError(t, err)
	require.Equal(t, uint32(3), total)
	require.Empty(t, page)
	filters["id"] = "b"
	total, page, err = cache.GetClientsByFilter(filters, 0, 100)
	require.NoError(t, err)
	require.Equal(t, uint32(1), total)
	require.Len(t, page, 1)
	require.Equal(t, "b", page[0].Proto().GetId())
}
