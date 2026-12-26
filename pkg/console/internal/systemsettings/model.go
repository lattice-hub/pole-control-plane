package systemsettings

import "time"

type PublishRequest struct {
	DraftRevision int64  `json:"draftRevision"`
	Description   string `json:"description,omitempty"`
}

type ManagedRevisionView struct {
	Revision    int64          `json:"revision"`
	State       string         `json:"state"`
	Values      map[string]any `json:"values"`
	CreatedBy   string         `json:"createdBy"`
	PublishedBy string         `json:"publishedBy,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
	PublishedAt *time.Time     `json:"publishedAt,omitempty"`
}

type ManagedDomainView struct {
	Component    string               `json:"component"`
	Domain       string               `json:"domain"`
	Active       *ManagedRevisionView `json:"active,omitempty"`
	Draft        *ManagedRevisionView `json:"draft,omitempty"`
	ApplyStatus  string               `json:"applyStatus"`
	ApplyMessage string               `json:"applyMessage,omitempty"`
}

type SaveManagedDraftRequest struct {
	ExpectedDraftRevision int64          `json:"expectedDraftRevision"`
	Values                map[string]any `json:"values"`
}
