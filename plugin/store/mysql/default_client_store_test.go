package sqldb

import (
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestNewStoreInitializesClientStore(t *testing.T) {
	masterDB, masterMock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = masterDB.Close() })
	slaveDB, slaveMock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = slaveDB.Close() })

	s := &stableStore{master: &BaseDB{DB: masterDB}, slave: &BaseDB{DB: slaveDB}}
	s.newStore()
	require.NotNil(t, s.clientStore)
	require.Same(t, s.master, s.clientStore.master)
	require.Same(t, s.slave, s.clientStore.slave)

	columns := []string{"id", "host", "type", "version", "region", "zone", "campus", "flag", "target", "port", "protocol", "path", "ctime", "mtime"}
	query := regexp.QuoteMeta("from client left join client_stat on client.id = client_stat.client_id where client.mtime >= FROM_UNIXTIME(?)")
	tests := []struct {
		name        string
		mtime       int64
		firstUpdate bool
		querySuffix string
		id          string
		flag        int
		valid       bool
	}{
		{name: "first update", mtime: 100, firstUpdate: true, querySuffix: " and flag = 0", id: "active-client", valid: true},
		{name: "incremental update", mtime: 110, id: "deleted-client", flag: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rows := sqlmock.NewRows(columns).AddRow(tc.id, "host", "", "v1", "", "", "", tc.flag, "", 0, "", "", int64(90), tc.mtime+1)
			slaveMock.ExpectQuery(query + regexp.QuoteMeta(tc.querySuffix) + "$").
				WithArgs(tc.mtime).
				WillReturnRows(rows)

			clients, err := s.GetMoreClients(time.Unix(tc.mtime, 0), tc.firstUpdate)
			require.NoError(t, err)
			require.Len(t, clients, 1)
			client := clients[tc.id]
			require.NotNil(t, client)
			require.Equal(t, tc.id, client.Proto().GetId())
			require.Equal(t, "host", client.Proto().GetHost())
			require.Equal(t, tc.valid, client.Valid())
			require.Equal(t, time.Unix(tc.mtime+1, 0), client.ModifyTime())
		})
	}

	masterMock.ExpectBegin()
	masterMock.ExpectExec(regexp.QuoteMeta("delete from client_stat where client_id in (?)")).
		WithArgs("deleted-client").WillReturnResult(sqlmock.NewResult(0, 1))
	masterMock.ExpectExec(regexp.QuoteMeta("update client set flag = 1, mtime = sysdate() where id in ( ?)")).
		WithArgs("deleted-client").WillReturnResult(sqlmock.NewResult(0, 1))
	masterMock.ExpectCommit()
	require.NoError(t, s.BatchDeleteClients([]string{"deleted-client"}))
	require.NoError(t, masterMock.ExpectationsWereMet())
	require.NoError(t, slaveMock.ExpectationsWereMet())
}
