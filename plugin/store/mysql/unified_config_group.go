package sqldb

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/pole-io/pole-server/apis/store"
)

var _ store.UnifiedConfigGroupStore = (*stableStore)(nil)

var unifiedConfigGroupSchema = []string{
	`CREATE TABLE IF NOT EXISTS unified_config_group (
		group_name VARCHAR(128) NOT NULL PRIMARY KEY,
		description TEXT NOT NULL,
		revision CHAR(36) NOT NULL
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin`,
	`CREATE TABLE IF NOT EXISTS unified_config_group_environment (
		environment VARCHAR(128) NOT NULL,
		group_name VARCHAR(128) NOT NULL,
		PRIMARY KEY (environment, group_name),
		INDEX idx_config_group_environment (group_name, environment)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin`,
}

const unifiedConfigGroupColumns = `g.group_name, g.description, g.revision, binding.environment,
	last_operation.actor, DATE_FORMAT(last_operation.operated_at, ` + unifiedConfigOperationTimeFormat + `), last_operation.kind`

const unifiedConfigGroupOperationJoin = `LEFT JOIN unified_config_last_operation last_operation
	ON last_operation.environment = '' AND last_operation.group_name = g.group_name AND last_operation.config_name = ''`

// ListConfigGroups 按环境和分组名分页，同一条查询返回分组修订和完整环境范围。
func (s *stableStore) ListConfigGroups(ctx context.Context, environment, after string, limit int) ([]store.ConfigGroup, error) {
	return s.queryUnifiedConfigGroups(ctx, `SELECT `+unifiedConfigGroupColumns+`
		FROM (SELECT group_name FROM unified_config_group_environment
		      WHERE environment = ? AND group_name > ? ORDER BY group_name LIMIT ?) candidates
		JOIN unified_config_group g ON g.group_name = candidates.group_name
		JOIN unified_config_group_environment binding ON binding.group_name = g.group_name
		`+unifiedConfigGroupOperationJoin+`
		ORDER BY g.group_name, binding.environment`, environment, after, limit)
}

// ReadConfigGroup 按名称读取分组和绑定，分组缺失返回 nil。
func (s *stableStore) ReadConfigGroup(ctx context.Context, name string) (*store.ConfigGroup, error) {
	groups, err := s.queryUnifiedConfigGroups(ctx, `SELECT `+unifiedConfigGroupColumns+`
		FROM unified_config_group g
		JOIN unified_config_group_environment binding ON binding.group_name = g.group_name
		`+unifiedConfigGroupOperationJoin+`
		WHERE g.group_name = ? ORDER BY binding.environment`, name)
	if err != nil || len(groups) == 0 {
		return nil, err
	}
	return &groups[0], nil
}

func (s *stableStore) queryUnifiedConfigGroups(ctx context.Context, query string, args ...any) ([]store.ConfigGroup, error) {
	rows, err := s.master.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var groups []store.ConfigGroup
	for rows.Next() {
		var group store.ConfigGroup
		var environment string
		var operation unifiedConfigOperationRow
		if err := rows.Scan(&group.Name, &group.Description, &group.Revision, &environment, &operation.actor, &operation.at, &operation.kind); err != nil {
			return nil, err
		}
		last := len(groups) - 1
		if last >= 0 && groups[last].Name == group.Name {
			groups[last].Environments = append(groups[last].Environments, environment)
			continue
		}
		group.Environments = []string{environment}
		group.LastOperation = operation.value()
		groups = append(groups, group)
	}
	return groups, rows.Err()
}

type configEnvironmentReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// readUnifiedConfigGroupEnvironments 返回按名称排序的权威环境范围，nil 表示分组尚未建立。
func readUnifiedConfigGroupEnvironments(ctx context.Context, reader configEnvironmentReader, group string) ([]string, error) {
	return queryUnifiedConfigEnvironments(ctx, reader, `SELECT environment FROM unified_config_group_environment
		WHERE group_name = ? ORDER BY environment`, group)
}

func queryUnifiedConfigEnvironments(ctx context.Context, reader configEnvironmentReader, query string, args ...any) ([]string, error) {
	rows, err := reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var environments []string
	for rows.Next() {
		var environment string
		if err := rows.Scan(&environment); err != nil {
			return nil, err
		}
		environments = append(environments, environment)
	}
	return environments, rows.Err()
}

func readUnifiedConfigGroupRevision(ctx context.Context, tx *sql.Tx, name string) (string, error) {
	var revision string
	err := tx.QueryRowContext(ctx, `SELECT revision FROM unified_config_group WHERE group_name = ? FOR UPDATE`, name).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return revision, err
}

// SaveConfigGroup 原子写入分组元信息和环境范围。空修订用于首次创建，更新必须匹配已读取的修订。
// 先锁定新范围内的环境，再取得配置时钟锁，使关联、环境删除和文件写入有一致的先后顺序。
func (s *stableStore) SaveConfigGroup(ctx context.Context, group store.ConfigGroup, expectedRevision string) (*store.ConfigGroup, error) {
	group.LastOperation = nil
	environments := slices.Clone(group.Environments)
	slices.Sort(environments)
	allowed := make(map[string]struct{}, len(environments))
	for _, environment := range environments {
		allowed[environment] = struct{}{}
	}
	if len(environments) == 0 || len(allowed) != len(environments) {
		return nil, errors.New("configuration group requires at least one unique environment")
	}

	tx, err := s.master.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, environment := range environments {
		if err := lockUnifiedConfigNamespace(ctx, tx, environment); err != nil {
			return nil, err
		}
	}
	if _, err := readUnifiedConfigClock(ctx, tx, true); err != nil {
		return nil, err
	}
	current, err := readUnifiedConfigGroupRevision(ctx, tx, group.Name)
	if err != nil {
		return nil, err
	}
	if current != expectedRevision {
		return nil, store.ErrConfigGroupConflict
	}

	var previous []string
	if current == "" {
		if err := checkLegacyUnifiedConfigGroup(ctx, tx, group.Name, allowed); err != nil {
			return nil, err
		}
	} else {
		previous, err = readUnifiedConfigGroupEnvironments(ctx, tx, group.Name)
		if err != nil {
			return nil, err
		}
		if !containsConfigEnvironments(allowed, previous) {
			used, err := queryUnifiedConfigEnvironments(ctx, tx, `SELECT DISTINCT environment FROM unified_config_state WHERE group_name = ?`, group.Name)
			if err != nil {
				return nil, err
			}
			if !containsConfigEnvironments(allowed, used) {
				return nil, store.ErrConfigGroupEnvironmentInUse
			}
		}
	}

	// UUID 使删除重建后的分组不会接受上一次创建时的旧修订。
	revision, err := uuid.NewRandom()
	if err != nil {
		return nil, err
	}
	group.Revision = revision.String()
	kind := "group_updated"
	if current == "" {
		kind = "group_created"
		_, err = tx.ExecContext(ctx, `INSERT INTO unified_config_group (group_name, description, revision) VALUES (?, ?, ?)`, group.Name, group.Description, group.Revision)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE unified_config_group SET description = ?, revision = ? WHERE group_name = ?`, group.Description, group.Revision, group.Name)
	}
	if err != nil {
		return nil, err
	}
	if !slices.Equal(previous, environments) {
		if current != "" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM unified_config_group_environment WHERE group_name = ?`, group.Name); err != nil {
				return nil, err
			}
		}
		for _, environment := range environments {
			if _, err := tx.ExecContext(ctx, `INSERT INTO unified_config_group_environment (environment, group_name) VALUES (?, ?)`, environment, group.Name); err != nil {
				return nil, err
			}
		}
	}
	operation := &store.ConfigOperation{Actor: store.ConfigActor(ctx), Kind: kind}
	if err := writeUnifiedConfigOperation(ctx, tx, "", group.Name, "", operation.Actor, operation.Kind); err != nil {
		return nil, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT DATE_FORMAT(operated_at, `+unifiedConfigOperationTimeFormat+`)
		FROM unified_config_last_operation WHERE environment = '' AND group_name = ? AND config_name = ''`, group.Name).Scan(&operation.At); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	group.Environments = environments
	group.LastOperation = operation
	return &group, nil
}

func containsConfigEnvironments(allowed map[string]struct{}, environments []string) bool {
	for _, environment := range environments {
		if _, exists := allowed[environment]; !exists {
			return false
		}
	}
	return true
}

// checkLegacyUnifiedConfigGroup 避免纳管收窄已有范围，也避免将缺少共享正文的旧草稿带入继承链。
func checkLegacyUnifiedConfigGroup(ctx context.Context, tx *sql.Tx, name string, allowed map[string]struct{}) error {
	used, err := queryUnifiedConfigEnvironments(ctx, tx, `SELECT environment FROM unified_config_state WHERE group_name = ?
		UNION SELECT environment FROM unified_config_file_environment WHERE group_name = ?`, name, name)
	if err != nil {
		return err
	}
	if !containsConfigEnvironments(allowed, used) {
		return store.ErrConfigGroupLegacyScope
	}
	var missingTemplate bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM unified_config_state s
		LEFT JOIN unified_config_file_template t ON t.group_name = s.group_name AND t.config_name = s.config_name
		WHERE s.group_name = ? AND t.key_hash IS NULL)`, name).Scan(&missingTemplate)
	if err != nil {
		return err
	}
	if missingTemplate {
		return store.ErrConfigGroupLegacyTemplate
	}
	return nil
}

// DeleteConfigGroup 在同一事务中检查修订与资源引用，只有空组可删除。
func (s *stableStore) DeleteConfigGroup(ctx context.Context, name, expectedRevision string) error {
	tx, err := s.master.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := readUnifiedConfigClock(ctx, tx, true); err != nil {
		return err
	}
	current, err := readUnifiedConfigGroupRevision(ctx, tx, name)
	if err != nil {
		return err
	}
	if current == "" || current != expectedRevision {
		return store.ErrConfigGroupConflict
	}

	var inUse bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM unified_config_file_template WHERE group_name = ?)
		OR EXISTS (SELECT 1 FROM unified_config_state WHERE group_name = ?)`, name, name).Scan(&inUse)
	if err != nil {
		return err
	}
	if inUse {
		return store.ErrConfigGroupInUse
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM unified_config_group_environment WHERE group_name = ?`, name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM unified_config_group WHERE group_name = ?`, name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM unified_config_last_operation
		WHERE environment = '' AND group_name = ? AND config_name = ''`, name); err != nil {
		return err
	}
	return tx.Commit()
}
