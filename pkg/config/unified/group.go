package unified

import (
	"context"
	"errors"
	"slices"
	"unicode/utf8"

	"github.com/google/uuid"

	configv1 "github.com/pole-io/specification/source/go/api/v1/config"
	"github.com/pole-io/specification/source/go/api/v1/model"

	"github.com/pole-io/pole-server/apis/store"
)

const configGroupPageSize = 100

// ConfigGroupList 是单环境分组列表，NextAfter 指向下一页所需的最后一个组名。
type ConfigGroupList struct {
	Items     []store.ConfigGroup `json:"items"`
	NextAfter string              `json:"nextAfter,omitempty"`
}

func (s *Service) groupStore() (store.UnifiedConfigGroupStore, error) {
	groups, ok := s.storage.(store.UnifiedConfigGroupStore)
	if !ok {
		return nil, errors.New("configuration group store unavailable")
	}
	return groups, nil
}

func groupKey(environment, group string) *configv1.ConfigKey {
	return &configv1.ConfigKey{Environment: environment, Group: group, Name: "_"}
}

// ListGroups 仅列出当前 Inspect 环境绑定的分组。
func (s *Service) ListGroups(ctx context.Context, environment, after string) (*ConfigGroupList, error) {
	if _, err := s.authorize(ctx, groupKey(environment, "_"), ActionInspect); err != nil {
		return nil, err
	}
	if after != "" {
		if err := validateKey(groupKey(environment, after)); err != nil {
			return nil, err
		}
	}
	groups, err := s.groupStore()
	if err != nil {
		return nil, err
	}
	items, err := groups.ListConfigGroups(ctx, environment, after, configGroupPageSize+1)
	if err != nil {
		return nil, err
	}
	result := &ConfigGroupList{Items: items}
	if len(items) > configGroupPageSize {
		result.Items = items[:configGroupPageSize]
		result.NextAfter = result.Items[configGroupPageSize-1].Name
	}
	for i := range result.Items {
		s.resolveOperationActor(result.Items[i].LastOperation)
	}
	if result.Items == nil {
		result.Items = []store.ConfigGroup{}
	}
	return result, nil
}

// SaveGroup 检查新旧环境的管理权限。存储层在同一事务检查修订和配置依赖。
func (s *Service) SaveGroup(ctx context.Context, group store.ConfigGroup, expectedRevision string) (*store.ConfigGroup, error) {
	if len(group.Environments) == 0 || len(group.Environments) > 64 ||
		len(group.Description) > 1024 || !utf8.ValidString(group.Description) {
		return nil, invalid("请选择 1 至 64 个绑定环境，描述最多 1024 字节")
	}
	if err := validateGroupRevision(expectedRevision); err != nil {
		return nil, err
	}
	var actor string
	seen := make(map[string]bool, len(group.Environments))
	for _, environment := range group.Environments {
		if seen[environment] {
			return nil, invalid("绑定环境不能重复")
		}
		var err error
		actor, err = s.authorize(ctx, groupKey(environment, group.Name), ActionManage)
		if err != nil {
			return nil, err
		}
		seen[environment] = true
	}
	groups, err := s.groupStore()
	if err != nil {
		return nil, err
	}
	old, err := groups.ReadConfigGroup(ctx, group.Name)
	if err != nil {
		return nil, err
	}
	currentRevision := ""
	if old != nil {
		currentRevision = old.Revision
		for _, environment := range old.Environments {
			if !seen[environment] {
				if _, err := s.authorize(ctx, groupKey(environment, group.Name), ActionManage); err != nil {
					return nil, err
				}
			}
		}
	}
	if currentRevision != expectedRevision {
		return nil, configGroupError(store.ErrConfigGroupConflict)
	}
	group.LastOperation = nil
	saved, err := groups.SaveConfigGroup(store.WithConfigActor(ctx, actor), group, expectedRevision)
	return saved, configGroupError(err)
}

// DeleteGroup 仅删除空分组。环境和文件的存在由存储层在 CAS 事务内检查。
func (s *Service) DeleteGroup(ctx context.Context, environment, name, expectedRevision string) error {
	if _, err := s.authorize(ctx, groupKey(environment, name), ActionManage); err != nil {
		return err
	}
	if expectedRevision == "" {
		return invalid("需要配置分组修订")
	}
	if err := validateGroupRevision(expectedRevision); err != nil {
		return err
	}
	groups, err := s.groupStore()
	if err != nil {
		return err
	}
	current, err := groups.ReadConfigGroup(ctx, name)
	if err != nil {
		return err
	}
	if current == nil || current.Revision != expectedRevision || !slices.Contains(current.Environments, environment) {
		return configGroupError(store.ErrConfigGroupConflict)
	}
	for _, bound := range current.Environments {
		if bound == environment {
			continue
		}
		if _, err := s.authorize(ctx, groupKey(bound, name), ActionManage); err != nil {
			return err
		}
	}
	return configGroupError(groups.DeleteConfigGroup(ctx, name, expectedRevision))
}

func validateGroupRevision(revision string) error {
	if revision != "" {
		id, err := uuid.Parse(revision)
		if err != nil || id.String() != revision {
			return invalid("无效的配置分组修订")
		}
	}
	return nil
}

func configGroupError(err error) error {
	switch {
	case errors.Is(err, store.ErrConfigGroupConflict):
		return conflict("分组已存在或已被更新，请刷新后重试")
	case errors.Is(err, store.ErrConfigGroupInUse):
		return conflict("分组内还有配置文件，无法删除")
	case errors.Is(err, store.ErrConfigGroupEnvironmentInUse):
		return conflict("待移除的环境中仍有该分组的配置草稿或发布历史")
	case errors.Is(err, store.ErrConfigGroupLegacyScope):
		return conflict("所选环境必须涵盖同名分组已有配置的全部环境")
	case errors.Is(err, store.ErrConfigGroupLegacyTemplate):
		return conflict("同名分组中有配置缺少共享模板，请先在配置详情保存共享模板")
	case errors.Is(err, store.ErrConfigFileGroupScope):
		return conflict("分组的绑定环境已变化，请刷新后重试")
	case errors.Is(err, store.ErrConfigGroupFileMissing):
		return missing("请先在该分组中创建配置文件")
	case errors.Is(err, store.ErrConfigGroupEnvironmentAbsent):
		return missing("该配置分组未绑定此环境")
	default:
		return err
	}
}

// ManagementErrorResponse 将 Console 管理错误转换为公开业务码，屏蔽持久化细节。
func ManagementErrorResponse(err error) *model.Response {
	return errorResponse(err)
}
