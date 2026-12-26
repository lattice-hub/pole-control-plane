package sqldb

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	configv1 "github.com/pole-io/specification/source/go/api/v1/config"

	"github.com/pole-io/pole-server/apis/store"
)

func testUnifiedConfigLastOperations(t *testing.T, ctx context.Context, writer, reader *stableStore) {
	const dev, stage = "operation-dev", "operation-stage"
	_, err := writer.master.DB.ExecContext(ctx, `INSERT INTO namespace (name, token, owner) VALUES (?, '', 'owner'), (?, '', 'owner')`, dev, stage)
	require.NoError(t, err)
	_, err = writer.master.DB.ExecContext(ctx, `SET time_zone = '+09:00'`)
	require.NoError(t, err)

	t.Run("GroupPagingAndRecreation", func(t *testing.T) {
		const historical, name = "operation-group-a", "operation-group-b"
		_, err := writer.master.DB.ExecContext(ctx, `INSERT INTO unified_config_group (group_name, description, revision) VALUES (?, '', ?)`, historical, uuid.NewString())
		require.NoError(t, err)
		_, err = writer.master.DB.ExecContext(ctx, `INSERT INTO unified_config_group_environment (environment, group_name) VALUES (?, ?)`, dev, historical)
		require.NoError(t, err)

		var before, after string
		require.NoError(t, writer.master.DB.QueryRowContext(ctx, `SELECT DATE_FORMAT(UTC_TIMESTAMP(6), `+unifiedConfigOperationTimeFormat+`)`).Scan(&before))
		group := store.ConfigGroup{Name: name, Environments: []string{stage, dev}, LastOperation: &store.ConfigOperation{Actor: "forged"}}
		created, err := writer.SaveConfigGroup(store.WithConfigActor(ctx, "creator"), group, "")
		require.NoError(t, err)
		requireUnifiedConfigOperation(t, created.LastOperation, "creator", "group_created")
		require.NoError(t, writer.master.DB.QueryRowContext(ctx, `SELECT DATE_FORMAT(UTC_TIMESTAMP(6), `+unifiedConfigOperationTimeFormat+`)`).Scan(&after))
		require.GreaterOrEqual(t, created.LastOperation.At, before)
		require.LessOrEqual(t, created.LastOperation.At, after)
		require.NoError(t, ensureUnifiedConfigSchema(reader.master))

		page, err := reader.ListConfigGroups(ctx, dev, "", 1)
		require.NoError(t, err)
		require.Len(t, page, 1)
		require.Equal(t, historical, page[0].Name)
		require.Nil(t, page[0].LastOperation)
		page, err = reader.ListConfigGroups(ctx, dev, page[0].Name, 1)
		require.NoError(t, err)
		require.Equal(t, []store.ConfigGroup{*created}, page)

		group.Description = "updated"
		updated, err := writer.SaveConfigGroup(store.WithConfigActor(ctx, "editor"), group, created.Revision)
		require.NoError(t, err)
		requireUnifiedConfigOperation(t, updated.LastOperation, "editor", "group_updated")
		_, err = writer.SaveConfigGroup(store.WithConfigActor(ctx, "rejected"), group, created.Revision)
		require.ErrorIs(t, err, store.ErrConfigGroupConflict)
		page, err = reader.ListConfigGroups(ctx, stage, "", 1)
		require.NoError(t, err)
		require.Equal(t, []store.ConfigGroup{*updated}, page)

		require.NoError(t, writer.DeleteConfigGroup(ctx, name, updated.Revision))
		var operationCount int
		require.NoError(t, reader.master.DB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM unified_config_last_operation WHERE environment = '' AND group_name = ? AND config_name = ''`, name).Scan(&operationCount))
		require.Zero(t, operationCount)
		recreated, err := writer.SaveConfigGroup(ctx, group, "")
		require.NoError(t, err)
		require.NotEqual(t, created.Revision, recreated.Revision)
		requireUnifiedConfigOperation(t, recreated.LastOperation, "", "group_created")
		read, err := reader.ReadConfigGroup(ctx, name)
		require.NoError(t, err)
		require.Equal(t, recreated, read)
	})

	t.Run("DirectoryProjectionAndRollback", func(t *testing.T) {
		const group = "operation-files"
		list := func(environment, name, token string, size uint32) *store.ConfigFilePage {
			t.Helper()
			page, err := reader.ListConfigFilesWithOperations(ctx, &configv1.ListConfigFilesRequest{Environment: environment, Group: group, Query: name, PageToken: token, PageSize: size})
			require.NoError(t, err)
			require.Len(t, page.Operations, len(page.List.GetItems()))
			return page
		}
		assertOperation := func(environment, name, actor, kind string) *store.ConfigOperation {
			t.Helper()
			page := list(environment, name, "", 2)
			require.Len(t, page.List.GetItems(), 1)
			require.Equal(t, name, page.List.GetItems()[0].GetKey().GetName())
			requireUnifiedConfigOperation(t, page.Operations[0], actor, kind)
			return page.Operations[0]
		}
		template := &configv1.ConfigFileTemplate{
			Key: &configv1.ConfigFileKey{Group: group, Name: "alpha"}, Environments: []string{dev, stage},
			Definition: &configv1.ConfigDefinition{Engine: "literal", Content: []byte("text")},
		}
		created, err := writer.SaveConfigFileTemplate(store.WithConfigActor(ctx, "template-creator"), template, 0)
		require.NoError(t, err)
		shared := assertOperation(dev, "alpha", "template-creator", "template_created")
		require.Equal(t, shared, assertOperation(stage, "alpha", "template-creator", "template_created"))

		alpha := &configv1.ConfigKey{Environment: dev, Group: group, Name: "alpha"}
		before, err := reader.ReadUnifiedConfig(ctx, alpha)
		require.NoError(t, err)
		draft, err := writer.UpdateUnifiedConfig(ctx, alpha, func(state *store.UnifiedConfigAggregate) (*store.UnifiedConfigChange, error) {
			state.Draft = &configv1.ConfigDraft{Key: alpha, Definition: template.Definition, Revision: 1}
			return &store.UnifiedConfigChange{Actor: "environment-writer", Kind: "draft_saved"}, nil
		})
		require.NoError(t, err)
		require.Equal(t, before.Cursor.GetPosition(), draft.Cursor.GetPosition())
		assertOperation(dev, "alpha", "environment-writer", "draft_saved")
		require.Equal(t, shared, assertOperation(stage, "alpha", "template-creator", "template_created"))

		template.Description = "edited template"
		_, err = writer.SaveConfigFileTemplate(store.WithConfigActor(ctx, "template-editor"), template, created.Revision)
		require.NoError(t, err)
		shared = assertOperation(dev, "alpha", "template-editor", "template_updated")
		require.Equal(t, shared, assertOperation(stage, "alpha", "template-editor", "template_updated"))

		_, err = writer.master.DB.ExecContext(ctx, `CREATE TRIGGER unified_config_test_abort_operation
			BEFORE INSERT ON unified_config_event FOR EACH ROW
			SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'injected event failure'`)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := writer.master.DB.ExecContext(ctx, `DROP TRIGGER IF EXISTS unified_config_test_abort_operation`)
			require.NoError(t, err)
		})
		offline := func(state *store.UnifiedConfigAggregate) (*store.UnifiedConfigChange, error) {
			state.Offline = true
			return &store.UnifiedConfigChange{Actor: "operator", Kind: "offline", Runtime: true}, nil
		}
		_, err = writer.UpdateUnifiedConfig(ctx, alpha, offline)
		require.ErrorContains(t, err, "injected event failure")
		require.Equal(t, shared, assertOperation(dev, "alpha", "template-editor", "template_updated"))
		rolledBack, err := reader.ReadUnifiedConfig(ctx, alpha)
		require.NoError(t, err)
		require.False(t, rolledBack.State.Offline)
		require.Equal(t, draft.Cursor.GetPosition(), rolledBack.Cursor.GetPosition())
		_, err = writer.master.DB.ExecContext(ctx, `DROP TRIGGER unified_config_test_abort_operation`)
		require.NoError(t, err)
		published, err := writer.UpdateUnifiedConfig(ctx, alpha, offline)
		require.NoError(t, err)
		require.Equal(t, draft.Cursor.GetPosition()+1, published.Cursor.GetPosition())
		last := assertOperation(dev, "alpha", "operator", "offline")
		require.Equal(t, shared, assertOperation(stage, "alpha", "template-editor", "template_updated"))

		beta := &configv1.ConfigKey{Environment: dev, Group: group, Name: "beta"}
		_, hash, err := unifiedConfigIdentity(beta)
		require.NoError(t, err)
		payload, err := json.Marshal(&store.UnifiedConfigAggregate{Key: beta})
		require.NoError(t, err)
		_, err = writer.master.DB.ExecContext(ctx, `INSERT INTO unified_config_state (key_hash, environment, group_name, config_name, state)
			VALUES (?, ?, ?, ?, ?)`, hash, dev, group, beta.Name, payload)
		require.NoError(t, err)
		first := list(dev, "", "", 1)
		require.Len(t, first.List.GetItems(), 1)
		require.Equal(t, "alpha", first.List.GetItems()[0].GetKey().GetName())
		require.Equal(t, []*store.ConfigOperation{last}, first.Operations)
		require.NotEmpty(t, first.List.GetNextPageToken())
		second := list(dev, "", first.List.GetNextPageToken(), 1)
		require.Len(t, second.List.GetItems(), 1)
		require.Equal(t, "beta", second.List.GetItems()[0].GetKey().GetName())
		require.Nil(t, second.Operations[0])
		require.Empty(t, second.List.GetNextPageToken())

		restricted := &configv1.ConfigKey{Environment: stage, Group: group, Name: "restricted"}
		_, err = writer.UpdateUnifiedConfig(ctx, restricted, func(state *store.UnifiedConfigAggregate) (*store.UnifiedConfigChange, error) {
			state.Draft = &configv1.ConfigDraft{Key: restricted, Definition: template.Definition, Revision: 1}
			return &store.UnifiedConfigChange{Actor: "stage-writer", Kind: "draft_saved"}, nil
		})
		require.NoError(t, err)
		_, err = writer.SaveConfigFileTemplate(store.WithConfigActor(ctx, "dev-only"), &configv1.ConfigFileTemplate{
			Key: &configv1.ConfigFileKey{Group: group, Name: restricted.Name}, Environments: []string{dev}, Definition: template.Definition,
		}, 0)
		require.NoError(t, err)
		assertOperation(dev, restricted.Name, "dev-only", "template_created")
		assertOperation(stage, restricted.Name, "stage-writer", "draft_saved")
		require.False(t, list(stage, restricted.Name, "", 2).List.GetItems()[0].GetHasSharedTemplate())
	})
}

func requireUnifiedConfigOperation(t *testing.T, operation *store.ConfigOperation, actor, kind string) {
	t.Helper()
	require.NotNil(t, operation)
	require.Equal(t, actor, operation.Actor)
	require.Equal(t, kind, operation.Kind)
	_, err := time.Parse("2006-01-02T15:04:05.000000Z", operation.At)
	require.NoError(t, err)
}
