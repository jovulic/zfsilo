package converter_test

import (
	"testing"

	zfsilov1 "github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1"
	converterimpl "github.com/jovulic/zfsilo/app/internal/converter/impl"
	"github.com/jovulic/zfsilo/app/internal/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
)

func TestHostConversion(t *testing.T) {
	conv := converterimpl.HostConverterImpl{}

	t.Run("LOCAL connection round-trip", func(t *testing.T) {
		for _, runAsRoot := range []bool{false, true} {
			apiHost := &zfsilov1.Host{
				Id:   "hst_local",
				Name: "hosts/hst_local",
				Connection: &zfsilov1.Host_Connection{
					Type: &zfsilov1.Host_Connection_Local_{
						Local: &zfsilov1.Host_Connection_Local{RunAsRoot: runAsRoot},
					},
				},
				Role: &zfsilov1.Host_Role{
					Type: &zfsilov1.Host_Role_Server_{
						Server: &zfsilov1.Host_Role_Server{Endpoint: "give"},
					},
				},
				Ids:      []string{"iqn.2006-01.org.linux-iscsi.give"},
				Key:      "secret",
				ByConfig: true,
			}

			dbHost, err := conv.FromAPIToDB(apiHost)
			require.NoError(t, err)
			require.NotNil(t, dbHost)
			require.NotNil(t, dbHost.Connection.Data().Local)
			assert.Equal(t, database.HostConnectionTypeLocal, dbHost.Connection.Data().Type)
			assert.Equal(t, runAsRoot, dbHost.Connection.Data().Local.RunAsRoot)
			require.NotNil(t, dbHost.Role.Data().Server)
			assert.Equal(t, database.HostRoleTypeServer, dbHost.Role.Data().Type)
			assert.Equal(t, "give", dbHost.Role.Data().Server.Endpoint)

			roundTripped, err := conv.FromDBToAPI(dbHost)
			require.NoError(t, err)
			require.NotNil(t, roundTripped.Connection)
			require.NotNil(t, roundTripped.Connection.GetLocal())
			assert.Equal(t, runAsRoot, roundTripped.Connection.GetLocal().RunAsRoot)
			require.NotNil(t, roundTripped.Role)
			require.NotNil(t, roundTripped.Role.GetServer())
			assert.Equal(t, "give", roundTripped.Role.GetServer().Endpoint)
			assert.Equal(t, apiHost.Ids, roundTripped.Ids)
			assert.Equal(t, apiHost.Key, roundTripped.Key)
			assert.Equal(t, apiHost.ByConfig, roundTripped.ByConfig)
		}
	})

	t.Run("REMOTE connection and CLIENT role round-trip", func(t *testing.T) {
		apiHost := &zfsilov1.Host{
			Id:   "hst_take",
			Name: "hosts/hst_take",
			Connection: &zfsilov1.Host_Connection{
				Type: &zfsilov1.Host_Connection_Remote_{
					Remote: &zfsilov1.Host_Connection_Remote{
						Address:   "127.0.0.1",
						Port:      2222,
						Username:  "root",
						Password:  "pw",
						RunAsRoot: true,
					},
				},
			},
			Role: &zfsilov1.Host_Role{
				Type: &zfsilov1.Host_Role_Client_{
					Client: &zfsilov1.Host_Role_Client{},
				},
			},
		}

		dbHost, err := conv.FromAPIToDB(apiHost)
		require.NoError(t, err)
		require.NotNil(t, dbHost.Connection.Data().Remote)
		assert.Equal(t, database.HostConnectionTypeRemote, dbHost.Connection.Data().Type)

		roundTripped, err := conv.FromDBToAPI(dbHost)
		require.NoError(t, err)
		require.NotNil(t, roundTripped.Connection.GetRemote())
		assert.Equal(t, "127.0.0.1", roundTripped.Connection.GetRemote().Address)
		assert.Equal(t, int32(2222), roundTripped.Connection.GetRemote().Port)
		assert.Equal(t, "root", roundTripped.Connection.GetRemote().Username)
		assert.Equal(t, "pw", roundTripped.Connection.GetRemote().Password)
		assert.True(t, roundTripped.Connection.GetRemote().RunAsRoot)
		require.NotNil(t, roundTripped.Role.GetClient())
	})

	t.Run("nil host and nil API connection or role", func(t *testing.T) {
		gotDB, err := conv.FromAPIToDB(nil)
		require.NoError(t, err)
		assert.Nil(t, gotDB)

		gotAPI, err := conv.FromDBToAPI(nil)
		require.NoError(t, err)
		assert.Nil(t, gotAPI)

		dbHost, err := conv.FromAPIToDB(&zfsilov1.Host{Id: "hst_empty"})
		require.NoError(t, err)
		assert.Empty(t, dbHost.Connection.Data().Type)
		assert.Empty(t, dbHost.Role.Data().Type)

		apiHost, err := conv.FromDBToAPI(dbHost)
		require.NoError(t, err)
		assert.Nil(t, apiHost.Connection)
		assert.Nil(t, apiHost.Role)
	})

	t.Run("unset unknown and nil-nested DB connection and role map to nil", func(t *testing.T) {
		tests := []struct {
			name string
			host *database.Host
		}{
			{
				name: "empty types",
				host: &database.Host{ID: "hst_1"},
			},
			{
				name: "unknown non-empty types",
				host: &database.Host{
					ID:         "hst_2",
					Connection: datatypes.NewJSONType(database.HostConnection{Type: "SERIAL"}),
					Role:       datatypes.NewJSONType(database.HostRole{Type: "GATEWAY"}),
				},
			},
			{
				name: "LOCAL with nil pointer and SERVER with nil pointer",
				host: &database.Host{
					ID:         "hst_3",
					Connection: datatypes.NewJSONType(database.HostConnection{Type: database.HostConnectionTypeLocal}),
					Role:       datatypes.NewJSONType(database.HostRole{Type: database.HostRoleTypeServer}),
				},
			},
			{
				name: "REMOTE with nil pointer and CLIENT with nil pointer",
				host: &database.Host{
					ID:         "hst_4",
					Connection: datatypes.NewJSONType(database.HostConnection{Type: database.HostConnectionTypeRemote}),
					Role:       datatypes.NewJSONType(database.HostRole{Type: database.HostRoleTypeClient}),
				},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				apiHost, err := conv.FromDBToAPI(tc.host)
				require.NoError(t, err)
				assert.Nil(t, apiHost.Connection)
				assert.Nil(t, apiHost.Role)
			})
		}
	})
}
