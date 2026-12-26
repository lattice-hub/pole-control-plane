package store

import (
	"context"
	"errors"
)

var (
	ErrConfigGroupConflict          = errors.New("configuration group revision changed")
	ErrConfigGroupInUse             = errors.New("configuration group contains files")
	ErrConfigGroupEnvironmentInUse  = errors.New("configuration group environment has drafts or history")
	ErrConfigGroupLegacyScope       = errors.New("configuration group must include every existing file environment")
	ErrConfigGroupLegacyTemplate    = errors.New("configuration group has existing files without shared templates")
	ErrConfigFileGroupScope         = errors.New("configuration file environments differ from its group")
	ErrConfigGroupFileMissing       = errors.New("configuration group requires a shared file template")
	ErrConfigGroupEnvironmentAbsent = errors.New("configuration group is not bound to the environment")
)

// ConfigGroup 是配置文件共享的业务环境范围，Revision 用于管理更新的 CAS。
type ConfigGroup struct {
	Name          string           `json:"name"`
	Description   string           `json:"description,omitempty"`
	Environments  []string         `json:"environments"`
	Revision      string           `json:"revision"`
	LastOperation *ConfigOperation `json:"lastOperation,omitempty"`
}

// UnifiedConfigGroupStore 管理分组与环境绑定。同名历史文件仅在显式创建分组后纳入管理。
type UnifiedConfigGroupStore interface {
	ListConfigGroups(ctx context.Context, environment, after string, limit int) ([]ConfigGroup, error)
	ReadConfigGroup(ctx context.Context, name string) (*ConfigGroup, error)
	SaveConfigGroup(ctx context.Context, group ConfigGroup, expectedRevision string) (*ConfigGroup, error)
	DeleteConfigGroup(ctx context.Context, name, expectedRevision string) error
}
