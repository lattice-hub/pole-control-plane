package config

import (
	"github.com/emicklei/go-restful/v3"

	configv1 "github.com/pole-io/specification/source/go/api/v1/config"

	"github.com/pole-io/pole-server/apis/store"
)

type configFileRow struct {
	Key               *configv1.ConfigFileKey `json:"key"`
	Environment       string                  `json:"environment"`
	Description       string                  `json:"description,omitempty"`
	HasSharedTemplate bool                    `json:"hasSharedTemplate,omitempty"`
	HasDraft          bool                    `json:"hasDraft,omitempty"`
	HasActiveRelease  bool                    `json:"hasActiveRelease,omitempty"`
	Offline           bool                    `json:"offline,omitempty"`
	DraftRevision     uint64                  `json:"draftRevision,string,omitempty"`
	LastOperation     *store.ConfigOperation  `json:"lastOperation,omitempty"`
}

type configFileDirectory struct {
	Items         []configFileRow `json:"items"`
	NextPageToken string          `json:"nextPageToken,omitempty"`
}

func (h *HTTPServer) listConfigFiles(req *restful.Request, rsp *restful.Response) {
	input := &configv1.ListConfigFilesRequest{}
	if !h.readUnified(req, rsp, input) {
		return
	}
	ctx := unifiedContext(req, rsp)
	if req.QueryParameter("includeOperation") != "true" {
		result := h.unifiedService.ListFiles(ctx, input)
		writeUnified(req, rsp, result, unifiedHTTPStatus(result.GetCode()))
		return
	}
	page, err := h.unifiedService.ListFilePage(ctx, input, true)
	if err != nil {
		writeManagementJSON[configFileDirectory](req, rsp, nil, err)
		return
	}
	data := &configFileDirectory{
		Items:         make([]configFileRow, len(page.List.Items)),
		NextPageToken: page.List.NextPageToken,
	}
	for i, item := range page.List.Items {
		row := configFileRow{
			Key: item.GetKey(), Environment: item.GetEnvironment(), Description: item.GetDescription(),
			HasSharedTemplate: item.GetHasSharedTemplate(), HasDraft: item.GetHasDraft(),
			HasActiveRelease: item.GetHasActiveRelease(), Offline: item.GetOffline(), DraftRevision: item.GetDraftRevision(),
		}
		if len(page.Operations) != 0 {
			row.LastOperation = page.Operations[i]
		}
		data.Items[i] = row
	}
	writeManagementJSON(req, rsp, data, nil)
}
