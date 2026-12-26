package sqldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	configv1 "github.com/pole-io/specification/source/go/api/v1/config"

	"github.com/pole-io/pole-server/apis/store"
)

func TestConfigFileCASRollsBackOnConflict(t *testing.T) {
	s, m := newUnifiedSQLMock(t)
	key := &configv1.ConfigFileKey{Group: "g", Name: "n"}
	v := &configv1.ConfigFileTemplate{Key: key, Environments: []string{"a"}}
	m.ExpectBegin()
	m.ExpectQuery("SELECT kind FROM namespace").WithArgs("a").WillReturnRows(sqlmock.NewRows([]string{"kind"}).AddRow(0))
	m.ExpectQuery("SELECT epoch, position FROM unified_config_clock").WithArgs(unifiedConfigScope).WillReturnRows(sqlmock.NewRows([]string{"epoch", "position"}).AddRow(testUnifiedEpoch, 0))
	m.ExpectQuery("SELECT environment FROM unified_config_group_environment").WithArgs("g").WillReturnRows(sqlmock.NewRows([]string{"environment"}))
	m.ExpectExec("INSERT INTO unified_config_file_template").WithArgs(sqlmock.AnyArg(), "g", "n", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 0))
	m.ExpectQuery("SELECT revision,group_name,config_name").WithArgs(sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"revision", "group_name", "config_name"}).AddRow(2, "g", "n"))
	m.ExpectRollback()
	_, err := s.SaveConfigFileTemplate(context.Background(), v, 1)
	require.ErrorIs(t, err, store.ErrConfigFileConflict)
}

func TestConfigFilePageTokenIsScoped(t *testing.T) {
	s, _ := newUnifiedSQLMock(t)
	_, err := s.ListConfigFiles(context.Background(), &configv1.ListConfigFilesRequest{Environment: "prod", PageToken: "eyJFbnZpcm9ubWVudCI6ImRldiJ9"})
	require.ErrorIs(t, err, store.ErrUnifiedConfigCursorInvalid)
}

func TestConfigFileOperationsFollowDirectoryPage(t *testing.T) {
	s, mock := newUnifiedSQLMock(t)
	const query = `SELECT x.group_name.*LEFT JOIN unified_config_last_operation environment_operation.*LEFT JOIN unified_config_last_operation template_operation`
	const earlier, latest = "2026-12-26T18:00:01.012345Z", "2026-12-26T18:00:01.012346Z"
	columns := []string{"group", "name", "template", "state", "env_actor", "env_at", "env_kind", "template_actor", "template_at", "template_kind"}
	mock.ExpectQuery(query).WithArgs("dev", "g", "g", "", "", "", "", "", "", "dev", 3).
		WillReturnRows(sqlmock.NewRows(columns).
			AddRow("g", "alpha", nil, nil, "env-writer", earlier, "draft_saved", "template-writer", latest, "template_updated").
			AddRow("g", "beta", nil, nil, nil, nil, nil, nil, nil, nil).
			AddRow("g", "gamma", nil, nil, "env-writer", latest, "publish", "template-writer", latest, "template_updated"))
	request := &configv1.ListConfigFilesRequest{Environment: "dev", Group: "g", PageSize: 2}
	page, err := s.ListConfigFilesWithOperations(context.Background(), request)
	require.NoError(t, err)
	require.Len(t, page.List.GetItems(), 2)
	require.Equal(t, "alpha", page.List.GetItems()[0].GetKey().GetName())
	require.Equal(t, "beta", page.List.GetItems()[1].GetKey().GetName())
	require.Equal(t, []*store.ConfigOperation{{Actor: "template-writer", At: latest, Kind: "template_updated"}, nil}, page.Operations)
	require.NotEmpty(t, page.List.GetNextPageToken())

	mock.ExpectQuery(query).WithArgs("dev", "g", "g", "", "", "", "g", "g", "beta", "dev", 3).
		WillReturnRows(sqlmock.NewRows(columns).
			AddRow("g", "gamma", nil, nil, "env-writer", latest, "publish", "template-writer", latest, "template_updated"))
	request.PageToken = page.List.GetNextPageToken()
	page, err = s.ListConfigFilesWithOperations(context.Background(), request)
	require.NoError(t, err)
	require.Len(t, page.List.GetItems(), 1)
	require.Equal(t, "gamma", page.List.GetItems()[0].GetKey().GetName())
	require.Equal(t, []*store.ConfigOperation{{Actor: "env-writer", At: latest, Kind: "publish"}}, page.Operations)
	require.Empty(t, page.List.GetNextPageToken())
}

func TestConfigFileSaveRejectsDeletedEnvironment(t *testing.T) {
	s, m := newUnifiedSQLMock(t)
	m.ExpectBegin()
	m.ExpectQuery("SELECT kind FROM namespace").WithArgs("gone").WillReturnError(sql.ErrNoRows)
	m.ExpectRollback()
	_, err := s.SaveConfigFileTemplate(context.Background(), &configv1.ConfigFileTemplate{Key: &configv1.ConfigFileKey{Group: "g", Name: "n"}, Environments: []string{"gone"}}, 0)
	require.Error(t, err)
}

func TestConfigFileInventoryIncludesTemplateOnly(t *testing.T) {
	s, m := newUnifiedSQLMock(t)
	m.ExpectQuery("SELECT GREATEST\\(COUNT\\(\\*\\).*unified_config_state.*UNION.*unified_config_file_environment").WithArgs("stage", "stage").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	count, err := s.CountUnifiedConfigs(context.Background(), "stage")
	require.NoError(t, err)
	require.Equal(t, uint64(1), count)
}

func TestConfigFileCreateRejectsDifferentConcurrentDraft(t *testing.T) {
	s, m := newUnifiedSQLMock(t)
	key := &configv1.ConfigFileKey{Group: "g", Name: "n"}
	state := &store.UnifiedConfigAggregate{Key: &configv1.ConfigKey{Environment: "a", Group: "g", Name: "n"}, Draft: &configv1.ConfigDraft{Definition: &configv1.ConfigDefinition{Engine: "literal", Content: []byte("previous")}}}
	payload, err := json.Marshal(state)
	require.NoError(t, err)
	m.ExpectBegin()
	m.ExpectQuery("SELECT kind FROM namespace").WithArgs("a").WillReturnRows(sqlmock.NewRows([]string{"kind"}).AddRow(0))
	m.ExpectQuery("SELECT epoch, position FROM unified_config_clock").WithArgs(unifiedConfigScope).WillReturnRows(sqlmock.NewRows([]string{"epoch", "position"}).AddRow(testUnifiedEpoch, 0))
	m.ExpectQuery("SELECT environment FROM unified_config_group_environment").WithArgs("g").WillReturnRows(sqlmock.NewRows([]string{"environment"}))
	m.ExpectExec("INSERT INTO unified_config_file_template").WithArgs(sqlmock.AnyArg(), "g", "n", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectQuery("SELECT revision,group_name,config_name").WithArgs(sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"revision", "group_name", "config_name"}).AddRow(0, "g", "n"))
	m.ExpectQuery("SELECT state FROM unified_config_state WHERE key_hash = \\? LOCK IN SHARE MODE").WithArgs(sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"state"}).AddRow(payload))
	m.ExpectRollback()
	_, err = s.SaveConfigFileTemplate(context.Background(), &configv1.ConfigFileTemplate{Key: key, Environments: []string{"a"}, Definition: &configv1.ConfigDefinition{Engine: "literal", Content: []byte("new")}}, 0)
	require.ErrorIs(t, err, store.ErrConfigFileConflict)
}
