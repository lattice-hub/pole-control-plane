package utils

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/require"

	apimodel "github.com/pole-io/specification/source/go/api/v1/model"

	api "github.com/pole-io/pole-server/pkg/common/api/v1"
	commonutils "github.com/pole-io/pole-server/pkg/common/utils"
)

func TestHTTPErrorLanguage(t *testing.T) {
	confDir, err := filepath.Abs("../../../../deploy/conf")
	require.NoError(t, err)
	previous := commonutils.ConfDir
	commonutils.ConfDir = confDir + string(filepath.Separator)
	t.Cleanup(func() { commonutils.ConfDir = previous })

	shared := api.NewBatchQueryResponse(apimodel.Code_InvalidParameter)
	detail := api.NewBatchQueryResponseWithMsg(apimodel.Code_InvalidParameter, "invalid field")
	for _, tt := range []struct {
		name, query, accept string
		result              api.ResponseMessage
		want                string
	}{
		{"Chinese", "", "zh-CN,zh;q=0.9,en;q=0.8", shared, "参数非法"},
		{"English", "", "en-US", shared, "invalid parameter"},
		{"explicit Chinese", "?lang=zh", "en-US", shared, "参数非法"},
		{"explicit English", "?lang=en", "zh-CN", shared, "invalid parameter"},
		{"default", "", "", shared, "invalid parameter"},
		{"unknown", "", "ja", shared, "invalid parameter"},
		{"custom", "", "zh", detail, detail.GetInfo()},
		{"single", "", "zh", api.NewResponse(apimodel.Code_InvalidParameter), "参数非法"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := httptest.NewRequest(http.MethodGet, "/clients"+tt.query, nil)
			in.Header.Set("Accept-Language", tt.accept)
			out := httptest.NewRecorder()
			h := Handler{Request: restful.NewRequest(in), Response: restful.NewResponse(out)}
			h.WriteHeaderAndProto(tt.result)
			require.Equal(t, http.StatusBadRequest, out.Code)
			var response struct {
				Code uint32
				Info string
			}
			require.NoError(t, json.Unmarshal(out.Body.Bytes(), &response))
			require.Equal(t, uint32(apimodel.Code_InvalidParameter), response.Code)
			require.Equal(t, tt.want, response.Info)
			require.Equal(t, "invalid parameter", shared.GetInfo())
		})
	}
}

func TestLanguageIsNotAQueryFilter(t *testing.T) {
	req := restful.NewRequest(httptest.NewRequest(http.MethodGet, "/clients?lang=zh&limit=1", nil))
	require.Equal(t, map[string]string{"limit": "1"}, ParseQueryParams(req))
	require.Equal(t, "zh", req.QueryParameter("lang"))
}
