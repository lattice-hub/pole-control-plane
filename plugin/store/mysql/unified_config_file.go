package sqldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"

	"google.golang.org/protobuf/proto"

	configv1 "github.com/pole-io/specification/source/go/api/v1/config"

	"github.com/pole-io/pole-server/apis/store"
)

var _ store.ConfigFileOperationReader = (*stableStore)(nil)

// 管理目录按组关联范围展开共享模板，未纳入分组的历史模板继续使用文件绑定。
const unifiedConfigDirectory = `(
	SELECT environment, group_name, config_name, NULL AS template_hash FROM unified_config_state
	UNION ALL
	SELECT e.environment, e.group_name, e.config_name, e.key_hash
	FROM unified_config_file_environment e
	WHERE NOT EXISTS (SELECT 1 FROM unified_config_group g WHERE g.group_name=e.group_name)
	UNION ALL
	SELECT e.environment, t.group_name, t.config_name, t.key_hash
	FROM unified_config_group_environment e JOIN unified_config_file_template t ON t.group_name=e.group_name
)`

func configFileHash(k *configv1.ConfigFileKey) []byte {
	b, _ := json.Marshal([]string{k.GetGroup(), k.GetName()})
	h := sha256.Sum256(b)
	return h[:]
}

func (s *stableStore) ReadConfigFileTemplate(ctx context.Context, k *configv1.ConfigFileKey) (*configv1.ConfigFileTemplate, error) {
	tx, err := s.master.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var b []byte
	err = tx.QueryRowContext(ctx, `SELECT payload FROM unified_config_file_template WHERE key_hash=?`, configFileHash(k)).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v := &configv1.ConfigFileTemplate{}
	if err = proto.Unmarshal(b, v); err != nil {
		return nil, err
	}
	if v.GetKey().GetGroup() != k.GetGroup() || v.GetKey().GetName() != k.GetName() {
		return nil, errors.New("file key mismatch")
	}
	environments, err := readUnifiedConfigGroupEnvironments(ctx, tx, k.GetGroup())
	if err != nil {
		return nil, err
	}
	if len(environments) != 0 {
		v.Environments = environments
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return v, nil
}

func (s *stableStore) SaveConfigFileTemplate(ctx context.Context, t *configv1.ConfigFileTemplate, expected uint64) (*configv1.ConfigFileTemplate, error) {
	return s.saveConfigFileTemplate(ctx, t, expected, "")
}

// CreateConfigFileInGroup 校验分组修订后创建模板，避免过期请求落入旧文件级绑定。
func (s *stableStore) CreateConfigFileInGroup(ctx context.Context, t *configv1.ConfigFileTemplate, expectedGroupRevision string) (*configv1.ConfigFileTemplate, error) {
	if expectedGroupRevision == "" {
		return nil, store.ErrConfigGroupConflict
	}
	return s.saveConfigFileTemplate(ctx, t, 0, expectedGroupRevision)
}

func (s *stableStore) saveConfigFileTemplate(ctx context.Context, t *configv1.ConfigFileTemplate, expected uint64, expectedGroupRevision string) (*configv1.ConfigFileTemplate, error) {
	if expected == math.MaxUint64 {
		return nil, store.ErrConfigFileConflict
	}
	tx, err := s.master.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// 按稳定顺序锁定所有环境，防止绑定与环境删除并发交错。
	environments := append([]string(nil), t.Environments...)
	sort.Strings(environments)
	for _, environment := range environments {
		if err = lockUnifiedConfigNamespace(ctx, tx, environment); err != nil {
			return nil, err
		}
	}
	// 分组和环境聚合沿用同一锁序，避免文件在分组调整过程中按旧范围写入。
	if _, err = readUnifiedConfigClock(ctx, tx, true); err != nil {
		return nil, err
	}
	if expectedGroupRevision != "" {
		revision, err := readUnifiedConfigGroupRevision(ctx, tx, t.GetKey().GetGroup())
		if err != nil {
			return nil, err
		}
		if revision != expectedGroupRevision {
			return nil, store.ErrConfigGroupConflict
		}
	}
	groupEnvironments, err := readUnifiedConfigGroupEnvironments(ctx, tx, t.GetKey().GetGroup())
	if err != nil {
		return nil, err
	}
	managed := len(groupEnvironments) > 0
	if managed && !slices.Equal(environments, groupEnvironments) {
		return nil, store.ErrConfigFileGroupScope
	}
	// 插入占位行使首次并发创建也由数据库唯一键串行化。
	hash := configFileHash(t.GetKey())
	_, err = tx.ExecContext(ctx, `INSERT INTO unified_config_file_template (key_hash,group_name,config_name,payload,revision) VALUES (?,?,?, ?,0) ON DUPLICATE KEY UPDATE key_hash=key_hash`, hash, t.Key.Group, t.Key.Name, []byte{})
	if err != nil {
		return nil, err
	}
	var revision uint64
	var group, name string
	err = tx.QueryRowContext(ctx, `SELECT revision,group_name,config_name FROM unified_config_file_template WHERE key_hash=? FOR UPDATE`, hash).Scan(&revision, &group, &name)
	if err != nil {
		return nil, err
	}
	if group != t.Key.Group || name != t.Key.Name {
		return nil, errors.New("file key mismatch")
	}
	if revision != expected {
		return nil, store.ErrConfigFileConflict
	}
	if revision == 0 {
		// 与草稿写入共享行锁，缺失行的间隙锁也覆盖并发首次插入。
		for _, env := range environments {
			key, stateHash, err := unifiedConfigIdentity(&configv1.ConfigKey{Environment: env, Group: t.Key.Group, Name: t.Key.Name})
			if err != nil {
				return nil, err
			}
			var stateBytes []byte
			err = tx.QueryRowContext(ctx, `SELECT state FROM unified_config_state WHERE key_hash = ? LOCK IN SHARE MODE`, stateHash).Scan(&stateBytes)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			state := &store.UnifiedConfigAggregate{}
			if err = json.Unmarshal(stateBytes, state); err != nil {
				return nil, err
			}
			if !sameUnifiedConfigKey(state.Key, key) {
				return nil, errors.New("unified config stored identity mismatch")
			}
			if draft := state.GetDraft(); draft != nil && !store.SameConfigFileSharedDefinition(draft.GetDefinition(), t.GetDefinition()) {
				return nil, store.ErrConfigFileConflict
			}
		}
	}
	result := proto.Clone(t).(*configv1.ConfigFileTemplate)
	result.Revision = revision + 1
	if managed {
		result.Environments = nil
	}
	b, err := proto.Marshal(result)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE unified_config_file_template SET payload=?,revision=? WHERE key_hash=?`, b, result.Revision, hash)
	if err != nil {
		return nil, err
	}
	for _, env := range result.Environments {
		_, err = tx.ExecContext(ctx, `INSERT INTO unified_config_file_environment (environment,group_name,config_name,key_hash) VALUES (?,?,?,?) ON DUPLICATE KEY UPDATE key_hash=VALUES(key_hash)`, env, t.Key.Group, t.Key.Name, hash)
		if err != nil {
			return nil, err
		}
	}
	kind := "template_updated"
	if revision == 0 {
		kind = "template_created"
	}
	if err := writeUnifiedConfigOperation(ctx, tx, "", t.Key.Group, t.Key.Name, store.ConfigActor(ctx), kind); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if managed {
		result.Environments = groupEnvironments
	}
	return result, nil
}

type fileCursor struct{ Environment, Group, Query, LastGroup, LastName string }

func (s *stableStore) ListConfigFiles(ctx context.Context, req *configv1.ListConfigFilesRequest) (*configv1.ConfigFileList, error) {
	page, err := s.ListConfigFilesWithOperations(ctx, req)
	if err != nil {
		return nil, err
	}
	return page.List, nil
}

func (s *stableStore) ListConfigFilesWithOperations(ctx context.Context, req *configv1.ListConfigFilesRequest) (*store.ConfigFilePage, error) {
	cursor := fileCursor{Environment: req.Environment, Group: req.Group, Query: req.Query}
	if req.PageToken != "" {
		b, err := base64.RawURLEncoding.DecodeString(req.PageToken)
		if err != nil || len(b) > 2048 {
			return nil, store.ErrUnifiedConfigCursorInvalid
		}
		var c fileCursor
		if json.Unmarshal(b, &c) != nil || c.Environment != cursor.Environment || c.Group != cursor.Group || c.Query != cursor.Query {
			return nil, store.ErrUnifiedConfigCursorInvalid
		}
		cursor = c
	}
	size := int(req.PageSize)
	if size == 0 {
		size = 50
	}
	if size > 100 {
		return nil, store.ErrUnifiedConfigCursorInvalid
	}
	// 目录和当前环境聚合在单条 SQL 中读取。存在环境聚合的共享文件只返回一行。
	rows, err := s.master.DB.QueryContext(ctx, `SELECT x.group_name,x.config_name,t.payload,st.state,
			environment_operation.actor, DATE_FORMAT(environment_operation.operated_at, `+unifiedConfigOperationTimeFormat+`), environment_operation.kind,
			template_operation.actor, DATE_FORMAT(template_operation.operated_at, `+unifiedConfigOperationTimeFormat+`), template_operation.kind
		FROM (SELECT group_name,config_name,MAX(template_hash) AS template_hash FROM `+unifiedConfigDirectory+` entries
			WHERE environment=? AND (?='' OR group_name=?)
				AND (?='' OR LOCATE(?,group_name)>0 OR LOCATE(?,config_name)>0)
				AND (group_name>? OR (group_name=? AND config_name>?))
			GROUP BY group_name,config_name) x
		LEFT JOIN unified_config_file_template t ON t.key_hash=x.template_hash
		LEFT JOIN unified_config_state st ON st.environment=? AND st.group_name=x.group_name AND st.config_name=x.config_name
		LEFT JOIN unified_config_last_operation environment_operation ON environment_operation.environment=st.environment
			AND environment_operation.group_name=st.group_name AND environment_operation.config_name=st.config_name
		LEFT JOIN unified_config_last_operation template_operation ON template_operation.environment=''
			AND template_operation.group_name=t.group_name AND template_operation.config_name=t.config_name
		ORDER BY x.group_name,x.config_name LIMIT ?`, req.Environment, req.Group, req.Group, req.Query, req.Query, req.Query,
		cursor.LastGroup, cursor.LastGroup, cursor.LastName, req.Environment, size+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := &store.ConfigFilePage{List: &configv1.ConfigFileList{}}
	list := page.List
	for rows.Next() {
		var g, n string
		var t, b []byte
		var environmentOperation, templateOperation unifiedConfigOperationRow
		if err = rows.Scan(&g, &n, &t, &b, &environmentOperation.actor, &environmentOperation.at, &environmentOperation.kind,
			&templateOperation.actor, &templateOperation.at, &templateOperation.kind); err != nil {
			return nil, err
		}
		if len(list.Items) == size {
			last := list.Items[len(list.Items)-1].Key
			cursor.LastGroup = last.Group
			cursor.LastName = last.Name
			encoded, _ := json.Marshal(cursor)
			list.NextPageToken = base64.RawURLEncoding.EncodeToString(encoded)
			break
		}
		item := &configv1.ConfigFileSummary{Key: &configv1.ConfigFileKey{Group: g, Name: n}, Environment: req.Environment}
		if len(t) > 0 {
			v := &configv1.ConfigFileTemplate{}
			if err = proto.Unmarshal(t, v); err != nil {
				return nil, err
			}
			item.HasSharedTemplate = true
			item.Description = v.Description
		}
		if len(b) > 0 {
			state := &store.UnifiedConfigAggregate{}
			if err = json.Unmarshal(b, state); err != nil {
				return nil, fmt.Errorf("decode state: %w", err)
			}
			item.HasDraft = state.Draft != nil
			item.DraftRevision = state.GetDraft().GetRevision()
			item.Offline = state.Offline
			for _, m := range state.Members {
				if m.GetActive() {
					item.HasActiveRelease = true
					break
				}
			}
		}
		list.Items = append(list.Items, item)
		if templateOperation.at.String > environmentOperation.at.String {
			environmentOperation = templateOperation
		}
		page.Operations = append(page.Operations, environmentOperation.value())
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return page, nil
}
