package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/emicklei/go-restful/v3"

	apimodel "github.com/pole-io/specification/source/go/api/v1/model"

	"github.com/pole-io/pole-server/apis/pkg/types"
	"github.com/pole-io/pole-server/apis/store"
	"github.com/pole-io/pole-server/pkg/config/unified"
)

// 分组是 Console 管理资源，采用现有 JSON 响应信封，不进入 SDK 配置协议。
type listConfigGroupsRequest struct {
	Environment string `json:"environment"`
	After       string `json:"after"`
}

type saveConfigGroupRequest struct {
	Group            store.ConfigGroup `json:"group"`
	ExpectedRevision string            `json:"expectedRevision"`
}

type deleteConfigGroupRequest struct {
	Name             string `json:"name"`
	Environment      string `json:"environment"`
	ExpectedRevision string `json:"expectedRevision"`
}

func (h *HTTPServer) listConfigGroups(ctx context.Context, req listConfigGroupsRequest) (*unified.ConfigGroupList, error) {
	return h.unifiedService.ListGroups(ctx, req.Environment, req.After)
}

func (h *HTTPServer) saveConfigGroup(ctx context.Context, req saveConfigGroupRequest) (*store.ConfigGroup, error) {
	return h.unifiedService.SaveGroup(ctx, req.Group, req.ExpectedRevision)
}

func (h *HTTPServer) deleteConfigGroup(ctx context.Context, req deleteConfigGroupRequest) (*struct{}, error) {
	return nil, h.unifiedService.DeleteGroup(ctx, req.Environment, req.Name, req.ExpectedRevision)
}

func groupHandler[Request, Result any](h *HTTPServer, invoke func(context.Context, Request) (*Result, error)) restful.RouteFunction {
	return func(req *restful.Request, rsp *restful.Response) {
		req.Request.Body = http.MaxBytesReader(rsp, req.Request.Body, 64<<10)
		body, err := io.ReadAll(req.Request.Body)
		if err != nil {
			status := http.StatusBadRequest
			var maximum *http.MaxBytesError
			if errors.As(err, &maximum) {
				status = http.StatusRequestEntityTooLarge
			}
			writeUnified(req, rsp, unifiedFailure(apimodel.Code_InvalidParameter, "invalid request body"), status)
			return
		}
		var parsed *Request
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if !utf8.Valid(body) || decoder.Decode(&parsed) != nil || parsed == nil || decoder.Decode(new(any)) != io.EOF {
			writeUnified(req, rsp, unifiedFailure(apimodel.Code_InvalidParameter, "invalid group request"), http.StatusBadRequest)
			return
		}
		if h.unifiedService == nil {
			writeUnified(req, rsp, unifiedFailure(apimodel.Code_ConfigUnavailable, "unified configuration is unavailable"), http.StatusServiceUnavailable)
			return
		}
		result, err := invoke(unifiedContext(req, rsp), *parsed)
		writeManagementJSON(req, rsp, result, err)
	}
}

func writeManagementJSON[Result any](req *restful.Request, rsp *restful.Response, result *Result, err error) {
	if err != nil {
		failure := unified.ManagementErrorResponse(err)
		writeUnified(req, rsp, failure, unifiedHTTPStatus(failure.GetCode()))
		return
	}
	rsp.Header().Set("Content-Type", restful.MIME_JSON)
	rsp.Header().Set(types.HeaderRequestId, req.HeaderParameter(types.HeaderRequestId))
	_ = json.NewEncoder(rsp).Encode(struct {
		Code uint32  `json:"code"`
		Data *Result `json:"data,omitempty"`
	}{Code: uint32(apimodel.Code_ExecuteSuccess), Data: result})
}
