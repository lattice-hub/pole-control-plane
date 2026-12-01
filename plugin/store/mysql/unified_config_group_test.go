package sqldb

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	configv1 "github.com/pole-io/specification/source/go/api/v1/config"

	"github.com/pole-io/pole-server/apis/store"
)

func TestConfigGroupSaveRollsBackIfBindingFails(t *testing.T) {
	s, mock := newUnifiedSQLMock(t)
	failure := errors.New("binding write failed")
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT kind FROM namespace").WithArgs("a").WillReturnRows(sqlmock.NewRows([]string{"kind"}).AddRow(0))
	mock.ExpectQuery("SELECT kind FROM namespace").WithArgs("b").WillReturnRows(sqlmock.NewRows([]string{"kind"}).AddRow(0))
	mock.ExpectQuery("SELECT epoch, position FROM unified_config_clock").WithArgs(unifiedConfigScope).WillReturnRows(sqlmock.NewRows([]string{"epoch", "position"}).AddRow(testUnifiedEpoch, 0))
	mock.ExpectQuery("SELECT revision FROM unified_config_group").WithArgs("g").WillReturnRows(sqlmock.NewRows([]string{"revision"}))
	mock.ExpectQuery("SELECT environment FROM unified_config_state").WithArgs("g", "g").WillReturnRows(sqlmock.NewRows([]string{"environment"}))
	mock.ExpectQuery("SELECT EXISTS").WithArgs("g").WillReturnRows(sqlmock.NewRows([]string{"missing_template"}).AddRow(false))
	mock.ExpectExec("INSERT INTO unified_config_group ").WithArgs("g", "example", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO unified_config_group_environment").WithArgs("a", "g").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO unified_config_group_environment").WithArgs("b", "g").WillReturnError(failure)
	mock.ExpectRollback()

	saved, err := s.SaveConfigGroup(context.Background(), store.ConfigGroup{Name: "g", Description: "example", Environments: []string{"b", "a"}}, "")
	require.ErrorIs(t, err, failure)
	require.Nil(t, saved)
}

// testUnifiedConfigGroupMySQL 复用配置集成合同的独占测试库，覆盖主库读取、并发创建和历史数据纳管。
func testUnifiedConfigGroupMySQL(t *testing.T, first, second, observer *stableStore) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	const dev = "group-env-dev"
	const stage = "group-env-stage"
	const international = "group-env-界"
	_, err := first.master.DB.ExecContext(ctx, `INSERT INTO namespace (name, token, owner) VALUES (?, '', 'owner'), (?, '', 'owner'), (?, '', 'owner')`, dev, stage, international)
	require.NoError(t, err)

	t.Run("CreateAndPage", func(t *testing.T) {
		group := store.ConfigGroup{Name: "group-contract-a", Description: "share config", Environments: []string{international, stage, dev}}
		created, err := first.SaveConfigGroup(ctx, group, "")
		require.NoError(t, err)
		require.Equal(t, []string{dev, stage, international}, created.Environments)
		_, err = uuid.Parse(created.Revision)
		require.NoError(t, err)
		read, err := second.ReadConfigGroup(ctx, group.Name)
		require.NoError(t, err)
		require.Equal(t, created, read)
		scope, err := readUnifiedConfigGroupEnvironments(ctx, second.master.DB, group.Name)
		require.NoError(t, err)
		require.Equal(t, created.Environments, scope)

		other, err := first.SaveConfigGroup(ctx, store.ConfigGroup{Name: "group-contract-b", Environments: []string{stage}}, "")
		require.NoError(t, err)
		page, err := second.ListConfigGroups(ctx, stage, "", 1)
		require.NoError(t, err)
		require.Equal(t, []store.ConfigGroup{*created}, page)
		page, err = second.ListConfigGroups(ctx, stage, created.Name, 1)
		require.NoError(t, err)
		require.Equal(t, []store.ConfigGroup{*other}, page)
		page, err = second.ListConfigGroups(ctx, dev, created.Name, 1)
		require.NoError(t, err)
		require.Empty(t, page)

		require.NoError(t, first.DeleteConfigGroup(ctx, created.Name, created.Revision))
		read, err = second.ReadConfigGroup(ctx, group.Name)
		require.NoError(t, err)
		require.Nil(t, read)
		scope, err = readUnifiedConfigGroupEnvironments(ctx, second.master.DB, group.Name)
		require.NoError(t, err)
		require.Nil(t, scope)
		recreated, err := second.SaveConfigGroup(ctx, group, "")
		require.NoError(t, err)
		require.NotEqual(t, created.Revision, recreated.Revision)
		require.ErrorIs(t, first.DeleteConfigGroup(ctx, recreated.Name, created.Revision), store.ErrConfigGroupConflict)
	})

	t.Run("ConcurrentCreate", func(t *testing.T) {
		group := store.ConfigGroup{Name: "group-contract-race", Environments: []string{stage, dev}}
		start := make(chan struct{})
		results := make(chan error, 2)
		for _, database := range []*stableStore{first, second} {
			go func() {
				<-start
				_, err := database.SaveConfigGroup(ctx, group, "")
				results <- err
			}()
		}
		close(start)
		var successes, conflicts int
		for range 2 {
			err := <-results
			if err == nil {
				successes++
				continue
			}
			require.ErrorIs(t, err, store.ErrConfigGroupConflict)
			conflicts++
		}
		require.Equal(t, 1, successes)
		require.Equal(t, 1, conflicts)
	})

	t.Run("NamespaceDeleteWinsRejectsBinding", func(t *testing.T) {
		const environment = "group-env-delete-first"
		_, err := first.master.DB.ExecContext(ctx, `INSERT INTO namespace (name, token, owner) VALUES (?, '', 'owner')`, environment)
		require.NoError(t, err)
		deleting, err := first.CreateTransaction()
		require.NoError(t, err)
		defer func() { _ = deleting.Commit() }()
		locked, err := deleting.LockNamespace(environment)
		require.NoError(t, err)
		require.NotNil(t, locked)
		count, err := observer.CountUnifiedConfigs(ctx, environment)
		require.NoError(t, err)
		require.Zero(t, count)

		var connection uint64
		require.NoError(t, second.master.DB.QueryRowContext(ctx, `SELECT CONNECTION_ID()`).Scan(&connection))
		group := store.ConfigGroup{Name: "group-contract-delete-race", Environments: []string{dev, environment}}
		saved := make(chan error, 1)
		go func() {
			_, err := second.SaveConfigGroup(ctx, group, "")
			saved <- err
		}()
		// 在删除排它锁释放前观察到绑定确实等待，避免由启动顺序偶然通过。
		require.NoError(t, waitUnifiedConfigLock(ctx, observer.master.DB, connection))
		require.NoError(t, deleting.DeleteNamespace(environment))
		require.Equal(t, store.NotFoundNamespace, store.Code(<-saved))
		group.Environments = []string{dev}
		retried, err := observer.SaveConfigGroup(ctx, group, "")
		require.NoError(t, err)
		require.Equal(t, group.Environments, retried.Environments)
	})

	t.Run("LegacyAdoptionAndGuards", func(t *testing.T) {
		const name = "group-contract-legacy"
		definition := &configv1.ConfigDefinition{Engine: "literal", Content: []byte("one")}
		key := &configv1.ConfigKey{Environment: dev, Group: name, Name: "legacy.yaml"}
		_, err := first.UpdateUnifiedConfig(ctx, key, func(state *store.UnifiedConfigAggregate) (*store.UnifiedConfigChange, error) {
			state.Draft = &configv1.ConfigDraft{Key: key, Definition: definition, Revision: 1}
			state.Incarnation = uuid.NewString()
			return &store.UnifiedConfigChange{Kind: "draft_saved"}, nil
		})
		require.NoError(t, err)
		stageTemplate := &configv1.ConfigFileTemplate{Key: &configv1.ConfigFileKey{Group: name, Name: "stage.yaml"}, Definition: definition, Environments: []string{stage}}
		_, err = first.SaveConfigFileTemplate(ctx, stageTemplate, 0)
		require.NoError(t, err)

		for _, environment := range []string{dev, stage} {
			_, err := second.SaveConfigGroup(ctx, store.ConfigGroup{Name: name, Environments: []string{environment}}, "")
			require.ErrorIs(t, err, store.ErrConfigGroupLegacyScope)
		}
		incoming := store.ConfigGroup{Name: name, Environments: []string{dev, stage}}
		_, err = second.SaveConfigGroup(ctx, incoming, "")
		require.ErrorIs(t, err, store.ErrConfigGroupLegacyTemplate)

		devTemplate := &configv1.ConfigFileTemplate{Key: &configv1.ConfigFileKey{Group: name, Name: key.Name}, Definition: definition, Environments: []string{dev}}
		_, err = first.SaveConfigFileTemplate(ctx, devTemplate, 0)
		require.NoError(t, err)
		adopted, err := second.SaveConfigGroup(ctx, incoming, "")
		require.NoError(t, err)
		incoming.Environments = []string{stage}
		_, err = first.SaveConfigGroup(ctx, incoming, adopted.Revision)
		require.ErrorIs(t, err, store.ErrConfigGroupEnvironmentInUse)
		require.ErrorIs(t, first.DeleteConfigGroup(ctx, name, adopted.Revision), store.ErrConfigGroupInUse)

		incoming.Environments = []string{dev}
		updated, err := first.SaveConfigGroup(ctx, incoming, adopted.Revision)
		require.NoError(t, err)
		require.Equal(t, []string{dev}, updated.Environments)
		read, err := second.ReadConfigGroup(ctx, name)
		require.NoError(t, err)
		require.Equal(t, updated, read)
	})
}
