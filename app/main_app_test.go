package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/jovulic/zfsilo/app/internal/config"
	"github.com/jovulic/zfsilo/app/internal/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

func openMainTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	var conf config.Config
	conf.Database.DSN = filepath.Join(t.TempDir(), "main.db")
	conf.Database.EncryptionKey = "main-test-secret"
	db, err := database.WireDatabase(context.Background(), conf)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestSyncHosts_EncryptionZeroValuesAndRecovery(t *testing.T) {
	ctx := context.Background()
	db := openMainTestDB(t)

	var conf config.Config
	conf.Hosts = []config.ConfigHost{
		{
			ID:   "hst_give",
			Role: "SERVER",
			Connection: config.ConfigHostConnection{
				Type: "REMOTE",
				Remote: &config.ConfigHostConnectionRemote{
					Address:   "127.0.0.1",
					Port:      22,
					Username:  "root",
					Password:  "initial-pass",
					RunAsRoot: true,
				},
			},
			IDs:      []string{"iqn.2006-01.org.linux-iscsi.give"},
			Key:      "initial-key",
			Endpoint: "give",
		},
	}

	require.NoError(t, SyncHosts(ctx, db, conf))

	var created database.Host
	require.NoError(t, db.First(&created, "id = ?", "hst_give").Error)
	assert.Equal(t, "initial-key", created.Key)
	assert.Equal(t, "initial-pass", created.Connection.Data().Remote.Password)
	assert.True(t, created.Connection.Data().Remote.RunAsRoot)

	var rawKey, rawConn string
	require.NoError(t, db.Raw("SELECT key FROM hosts WHERE id = ?", "hst_give").Scan(&rawKey).Error)
	require.NoError(t, db.Raw("SELECT connection FROM hosts WHERE id = ?", "hst_give").Scan(&rawConn).Error)
	assert.NotEqual(t, "initial-key", rawKey)
	assert.NotContains(t, rawConn, "initial-pass")

	time.Sleep(10 * time.Millisecond)

	// Update secrets and clear Key / RunAsRoot.
	conf.Hosts[0].Key = "rotated-key"
	conf.Hosts[0].Connection.Remote.Password = "rotated-pass"
	conf.Hosts[0].Connection.Remote.RunAsRoot = false
	require.NoError(t, SyncHosts(ctx, db, conf))

	require.NoError(t, db.Raw("SELECT key FROM hosts WHERE id = ?", "hst_give").Scan(&rawKey).Error)
	require.NoError(t, db.Raw("SELECT connection FROM hosts WHERE id = ?", "hst_give").Scan(&rawConn).Error)
	assert.NotEqual(t, "rotated-key", rawKey)
	assert.NotContains(t, rawConn, "rotated-pass")

	var updated database.Host
	require.NoError(t, db.First(&updated, "id = ?", "hst_give").Error)
	assert.Equal(t, "rotated-key", updated.Key)
	assert.Equal(t, "rotated-pass", updated.Connection.Data().Remote.Password)
	assert.False(t, updated.Connection.Data().Remote.RunAsRoot)
	assert.True(t, created.CreateTime.Equal(updated.CreateTime))
	assert.True(t, updated.UpdateTime.After(created.UpdateTime))

	// Clear Key to "" and verify it persists.
	conf.Hosts[0].Key = ""
	require.NoError(t, SyncHosts(ctx, db, conf))
	var cleared database.Host
	require.NoError(t, db.First(&cleared, "id = ?", "hst_give").Error)
	assert.Empty(t, cleared.Key)
	assert.True(t, created.CreateTime.Equal(cleared.CreateTime))

	// Corrupt stored secrets directly in SQLite and verify SyncHosts still heals on update.
	corruptConn, err := json.Marshal(database.HostConnection{
		Type:   database.HostConnectionTypeRemote,
		Remote: &database.HostConnectionRemote{Password: "not-valid-base64!!!"},
	})
	require.NoError(t, err)
	require.NoError(t, db.Exec("UPDATE hosts SET key = ?, connection = ? WHERE id = ?", "bad-ciphertext!!!", string(corruptConn), "hst_give").Error)

	conf.Hosts[0].Key = "healed-key"
	conf.Hosts[0].Connection.Remote.Password = "healed-pass"
	require.NoError(t, SyncHosts(ctx, db, conf))

	var healed database.Host
	require.NoError(t, db.First(&healed, "id = ?", "hst_give").Error)
	assert.Equal(t, "healed-key", healed.Key)
	assert.Equal(t, "healed-pass", healed.Connection.Data().Remote.Password)

	// Corrupt secrets again, remove from config, and confirm SyncHosts deletes it without AfterFind failure.
	require.NoError(t, db.Exec("UPDATE hosts SET key = ?, connection = ? WHERE id = ?", "bad-ciphertext!!!", string(corruptConn), "hst_give").Error)
	conf.Hosts = nil
	require.NoError(t, SyncHosts(ctx, db, conf))

	var count int64
	require.NoError(t, db.Model(&database.Host{}).Where("id = ?", "hst_give").Count(&count).Error)
	assert.Equal(t, int64(0), count)
}

func TestSyncHosts_ReferenceProtectionAndCountError(t *testing.T) {
	ctx := context.Background()
	db := openMainTestDB(t)

	var conf config.Config
	conf.Hosts = []config.ConfigHost{
		{
			ID:         "hst_give",
			Role:       "SERVER",
			Connection: config.ConfigHostConnection{Type: "LOCAL", Local: &config.ConfigHostConnectionLocal{}},
			IDs:        []string{"iqn.2006-01.org.linux-iscsi.give"},
			Endpoint:   "give",
		},
		{
			ID:         "hst_take",
			Role:       "CLIENT",
			Connection: config.ConfigHostConnection{Type: "LOCAL", Local: &config.ConfigHostConnectionLocal{}},
			IDs:        []string{"iqn.2006-01.org.linux-iscsi.take"},
		},
		{
			ID:         "hst_unused",
			Role:       "CLIENT",
			Connection: config.ConfigHostConnection{Type: "LOCAL", Local: &config.ConfigHostConnectionLocal{}},
			IDs:        []string{"iqn.2006-01.org.linux-iscsi.unused"},
		},
	}
	require.NoError(t, SyncHosts(ctx, db, conf))

	// Reference both hst_give (server_host) and hst_take (client_host).
	require.NoError(t, db.Create(&database.Volume{
		ID:            "vol_pgdata",
		Name:          "volumes/vol_pgdata",
		DatasetID:     "tank/vol_pgdata",
		CapacityBytes: 1024 * 1024,
		ServerHost:    "hosts/hst_give",
		ClientHost:    "hosts/hst_take",
		Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
	}).Error)

	// Remove all hosts from config: only hst_unused should be deleted.
	conf.Hosts = nil
	require.NoError(t, SyncHosts(ctx, db, conf))

	var remaining []database.Host
	require.NoError(t, db.Select("id").Find(&remaining).Error)
	ids := make([]string, 0, len(remaining))
	for _, h := range remaining {
		ids = append(ids, h.ID)
	}
	assert.ElementsMatch(t, []string{"hst_give", "hst_take"}, ids)

	// Force Count query error by dropping volumes table; SyncHosts must return the error and keep referenced hosts.
	require.NoError(t, db.Exec("DROP TABLE volumes").Error)
	err := SyncHosts(ctx, db, conf)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to check volume references")

	var count int64
	require.NoError(t, db.Model(&database.Host{}).Count(&count).Error)
	assert.Equal(t, int64(2), count)
}
