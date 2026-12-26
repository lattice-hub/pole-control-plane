package sqldb

import (
	"context"
	"database/sql"

	"github.com/pole-io/pole-server/apis/store"
)

const unifiedConfigOperationTimeFormat = `'%Y-%m-%dT%H:%i:%s.%fZ'`

type unifiedConfigOperationRow struct {
	actor sql.NullString
	at    sql.NullString
	kind  sql.NullString
}

func (row unifiedConfigOperationRow) value() *store.ConfigOperation {
	if !row.at.Valid {
		return nil
	}
	return &store.ConfigOperation{Actor: row.actor.String, At: row.at.String, Kind: row.kind.String}
}

func writeUnifiedConfigOperation(ctx context.Context, tx *sql.Tx, environment, group, name, actor, kind string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO unified_config_last_operation
		(environment, group_name, config_name, actor, operated_at, kind)
		VALUES (?, ?, ?, ?, UTC_TIMESTAMP(6), ?)
		ON DUPLICATE KEY UPDATE actor = VALUES(actor), operated_at = VALUES(operated_at), kind = VALUES(kind)`,
		environment, group, name, actor, kind)
	return err
}
