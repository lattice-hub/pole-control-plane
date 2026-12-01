package sqldb

import "context"

// CountUnifiedConfigs 用于环境删除保护；持久配置按文件去重，空分组的环境绑定也阻止删除。
func (s *stableStore) CountUnifiedConfigs(ctx context.Context, environment string) (uint64, error) {
	var count uint64
	err := s.master.DB.QueryRowContext(ctx, `SELECT GREATEST(COUNT(*),
		EXISTS(SELECT 1 FROM unified_config_group_environment WHERE environment=?))
		FROM (SELECT DISTINCT group_name, config_name FROM `+unifiedConfigDirectory+` entries WHERE environment=?) files`,
		environment, environment).Scan(&count)
	return count, err
}

// CountUnifiedConfigsByEnvironment 返回主库内去重的配置文件数；空库返回空 map，查询失败返回错误。
func (s *stableStore) CountUnifiedConfigsByEnvironment(ctx context.Context) (map[string]uint64, error) {
	rows, err := s.master.DB.QueryContext(ctx, `SELECT environment, COUNT(*) FROM
		(SELECT DISTINCT environment, group_name, config_name FROM `+unifiedConfigDirectory+` entries) files GROUP BY environment`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]uint64)
	for rows.Next() {
		var environment string
		var count uint64
		if err := rows.Scan(&environment, &count); err != nil {
			return nil, err
		}
		counts[environment] = count
	}
	return counts, rows.Err()
}
