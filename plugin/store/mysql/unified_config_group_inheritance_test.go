package sqldb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	configv1 "github.com/pole-io/specification/source/go/api/v1/config"
	apimodel "github.com/pole-io/specification/source/go/api/v1/model"

	"github.com/pole-io/pole-server/apis/store"
	"github.com/pole-io/pole-server/pkg/config/unified"
)

func testUnifiedGroupFileInheritance(t *testing.T, ctx context.Context, writer, reader *stableStore) {
	t.Helper()
	const groupName = "group-inheritance"
	const dev, stage, prod = "inherit-dev", "inherit-stage", "inherit-prod"
	_, err := writer.master.DB.ExecContext(ctx, "INSERT INTO namespace (name,token,owner) VALUES (?,'','owner'),(?,'','owner'),(?,'','owner')", dev, stage, prod)
	require.NoError(t, err)
	group, err := writer.SaveConfigGroup(ctx, store.ConfigGroup{Name: groupName, Environments: []string{stage, dev}}, "")
	require.NoError(t, err)
	count, err := reader.CountUnifiedConfigs(ctx, stage)
	require.NoError(t, err)
	require.NotZero(t, count, "空分组也保护已绑定环境")
	counts, err := reader.CountUnifiedConfigsByEnvironment(ctx)
	require.NoError(t, err)
	require.Zero(t, counts[stage], "资源面板仍只统计文件")

	core, err := unified.New(writer, staleNamespaceAuthorization{})
	require.NoError(t, err)
	definition := &configv1.ConfigDefinition{Engine: "literal", Content: []byte("shared")}
	fileKey := &configv1.ConfigFileKey{Group: groupName, Name: "app.yaml"}
	stageKey := &configv1.ConfigKey{Group: groupName, Name: fileKey.Name, Environment: stage}
	veryEarly := core.SaveDraft(ctx, &configv1.SaveDraftRequest{Key: stageKey, Definition: definition})
	require.Equal(t, uint32(apimodel.Code_NotFoundResource), veryEarly.GetCode(), veryEarly.GetInfo())
	template := &configv1.ConfigFileTemplate{Key: fileKey, Definition: definition, Environments: []string{dev}}
	_, err = writer.SaveConfigFileTemplate(ctx, template, 0)
	require.ErrorIs(t, err, store.ErrConfigFileGroupScope)

	template.Environments = []string{stage, dev}
	created := core.SaveFileTemplateAtGroupRevision(ctx, &configv1.SaveFileTemplateRequest{Template: template}, group.Revision)
	require.Equal(t, uint32(apimodel.Code_ExecuteSuccess), created.GetCode(), created.GetInfo())
	saved := &configv1.ConfigFileTemplate{}
	require.NoError(t, created.GetData().UnmarshalTo(saved))
	require.Equal(t, []string{dev, stage}, saved.GetEnvironments())
	var physicalBindings int
	require.NoError(t, reader.master.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM unified_config_file_environment WHERE group_name=?", groupName).Scan(&physicalBindings))
	require.Zero(t, physicalBindings)
	require.ErrorIs(t, writer.DeleteConfigGroup(ctx, groupName, group.Revision), store.ErrConfigGroupInUse)

	// 组级增加环境后，现有模板自动出现在新环境目录，且文件正文的 CAS 不变。
	group.Environments = []string{dev, stage, prod}
	group, err = writer.SaveConfigGroup(ctx, *group, group.Revision)
	require.NoError(t, err)
	loaded, err := reader.ReadConfigFileTemplate(ctx, fileKey)
	require.NoError(t, err)
	require.Equal(t, group.Environments, loaded.GetEnvironments())
	require.Equal(t, saved.GetRevision(), loaded.GetRevision())
	_, err = writer.SaveConfigFileTemplate(ctx, saved, saved.GetRevision())
	require.ErrorIs(t, err, store.ErrConfigFileGroupScope)
	prodRequest := &configv1.ListConfigFilesRequest{Environment: prod, Group: groupName}
	prodFiles, err := reader.ListConfigFiles(ctx, prodRequest)
	require.NoError(t, err)
	require.Len(t, prodFiles.GetItems(), 1)
	require.True(t, prodFiles.GetItems()[0].GetHasSharedTemplate())
	require.False(t, prodFiles.GetItems()[0].GetHasDraft())
	require.False(t, prodFiles.GetItems()[0].GetHasActiveRelease())

	draft := core.SaveDraft(ctx, &configv1.SaveDraftRequest{Key: stageKey, Definition: definition})
	require.Equal(t, uint32(apimodel.Code_ExecuteSuccess), draft.GetCode(), draft.GetInfo())
	published := core.Publish(ctx, &configv1.PublishRequest{
		Key: stageKey, ExpectedDraftRevision: 1, Kind: configv1.ReleaseKind_RELEASE_KIND_NORMAL,
	})
	require.Equal(t, uint32(apimodel.Code_ExecuteSuccess), published.GetCode(), published.GetInfo())
	currentStage, err := reader.ReadUnifiedConfigRuntime(ctx, stageKey)
	require.NoError(t, err)
	require.Len(t, currentStage.State.GetMembers(), 1)
	require.True(t, currentStage.State.GetMembers()[0].GetActive())
	prodKey := &configv1.ConfigKey{Group: groupName, Name: fileKey.Name, Environment: prod}
	currentProd, err := reader.ReadUnifiedConfigRuntime(ctx, prodKey)
	require.NoError(t, err)
	require.Empty(t, currentProd.State.GetMembers())

	group.Environments = []string{dev, prod}
	_, err = writer.SaveConfigGroup(ctx, *group, group.Revision)
	require.ErrorIs(t, err, store.ErrConfigGroupEnvironmentInUse)
	group.Environments = []string{dev, stage}
	_, err = writer.SaveConfigGroup(ctx, *group, group.Revision)
	require.NoError(t, err)
	prodFiles, err = reader.ListConfigFiles(ctx, prodRequest)
	require.NoError(t, err)
	require.Empty(t, prodFiles.GetItems())
	outsideScope := core.SaveDraft(ctx, &configv1.SaveDraftRequest{Key: prodKey, Definition: definition})
	require.Equal(t, uint32(apimodel.Code_NotFoundResource), outsideScope.GetCode(), outsideScope.GetInfo())
	count, err = reader.CountUnifiedConfigs(ctx, prod)
	require.NoError(t, err)
	require.Zero(t, count)

	// 打开创建界面后删除空组，即使随后按原环境重建，同名文件请求也只能重试。
	emptyGroup, err := writer.SaveConfigGroup(ctx, store.ConfigGroup{Name: "create-conflict", Environments: []string{dev}}, "")
	require.NoError(t, err)
	staleCreate := &configv1.ConfigFileTemplate{
		Key: &configv1.ConfigFileKey{Group: emptyGroup.Name, Name: fileKey.Name}, Definition: definition, Environments: emptyGroup.Environments,
	}
	require.NoError(t, writer.DeleteConfigGroup(ctx, emptyGroup.Name, emptyGroup.Revision))
	_, err = writer.CreateConfigFileInGroup(ctx, staleCreate, emptyGroup.Revision)
	require.ErrorIs(t, err, store.ErrConfigGroupConflict)
	recreated, err := writer.SaveConfigGroup(ctx, *emptyGroup, "")
	require.NoError(t, err)
	_, err = writer.CreateConfigFileInGroup(ctx, staleCreate, emptyGroup.Revision)
	require.ErrorIs(t, err, store.ErrConfigGroupConflict)
	_, err = writer.CreateConfigFileInGroup(ctx, staleCreate, recreated.Revision)
	require.NoError(t, err)
}
