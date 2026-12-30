package database_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jovulic/zfsilo/app/internal/config"
	"github.com/jovulic/zfsilo/app/internal/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

var cryptoTestDBCounter atomic.Int64

func openCryptoTestDB(t *testing.T, secret string) *gorm.DB {
	t.Helper()
	id := cryptoTestDBCounter.Add(1)
	name := fmt.Sprintf("%s_%d", strings.ReplaceAll(t.Name(), "/", "_"), id)
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", name)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)

	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, database.InitCrypto(db, secret))
	require.NoError(t, db.AutoMigrate(&database.Host{}, &database.Volume{}))
	return db
}

func TestEncryption(t *testing.T) {
	ctx := context.Background()

	t.Run("Host create consecutive updates and reload", func(t *testing.T) {
		db := openCryptoTestDB(t, "test-secret-key-that-is-long-enough")
		plainPassword := "super-secret-password"
		host := &database.Host{
			ID:  "host-1",
			Key: plainPassword,
			Connection: datatypes.NewJSONType(database.HostConnection{
				Type: database.HostConnectionTypeRemote,
				Remote: &database.HostConnectionRemote{
					Password: plainPassword,
				},
			}),
		}
		shallowConn := host.Connection.Data()

		require.NoError(t, db.Create(host).Error)
		assert.Equal(t, plainPassword, host.Key)
		assert.Equal(t, plainPassword, host.Connection.Data().Remote.Password)
		assert.Equal(t, plainPassword, shallowConn.Remote.Password)

		var rawKey string
		require.NoError(t, db.Raw("SELECT key FROM hosts WHERE id = ?", "host-1").Scan(&rawKey).Error)
		assert.NotEqual(t, plainPassword, rawKey)
		assert.NotEmpty(t, rawKey)

		var rawConnection string
		require.NoError(t, db.Raw("SELECT connection FROM hosts WHERE id = ?", "host-1").Scan(&rawConnection).Error)
		assert.NotContains(t, rawConnection, plainPassword)

		// Consecutive updates via Select("*").Omit("create_time").Updates and db.Save.
		host.Key = "updated-key-1"
		remote := *host.Connection.Data().Remote
		remote.Password = "updated-pass-1"
		host.Connection = datatypes.NewJSONType(database.HostConnection{
			Type:   database.HostConnectionTypeRemote,
			Remote: &remote,
		})
		shallowUpdated := host.Connection.Data()

		rows, err := gorm.G[*database.Host](db).Select("*").Omit("create_time").Updates(ctx, host) //nolint:unqueryvet // GORM Select("*") includes zero-value fields in UPDATE.
		require.NoError(t, err)
		assert.Equal(t, 1, rows)
		assert.Equal(t, "updated-key-1", host.Key)
		assert.Equal(t, "updated-pass-1", host.Connection.Data().Remote.Password)
		assert.Equal(t, "updated-pass-1", shallowUpdated.Remote.Password)

		var retrieved database.Host
		require.NoError(t, db.First(&retrieved, "id = ?", "host-1").Error)
		assert.Equal(t, "updated-key-1", retrieved.Key)
		assert.Equal(t, "updated-pass-1", retrieved.Connection.Data().Remote.Password)

		retrieved.Key = "updated-key-2"
		remote2 := *retrieved.Connection.Data().Remote
		remote2.Password = "updated-pass-2"
		retrieved.Connection = datatypes.NewJSONType(database.HostConnection{
			Type:   database.HostConnectionTypeRemote,
			Remote: &remote2,
		})
		require.NoError(t, db.Save(&retrieved).Error)
		assert.Equal(t, "updated-key-2", retrieved.Key)
		assert.Equal(t, "updated-pass-2", retrieved.Connection.Data().Remote.Password)

		var reloaded database.Host
		require.NoError(t, db.First(&reloaded, "id = ?", "host-1").Error)
		assert.Equal(t, "updated-key-2", reloaded.Key)
		assert.Equal(t, "updated-pass-2", reloaded.Connection.Data().Remote.Password)

		require.NoError(t, db.Raw("SELECT key FROM hosts WHERE id = ?", "host-1").Scan(&rawKey).Error)
		assert.NotEqual(t, "updated-key-2", rawKey)
		require.NoError(t, db.Raw("SELECT connection FROM hosts WHERE id = ?", "host-1").Scan(&rawConnection).Error)
		assert.NotContains(t, rawConnection, "updated-pass-2")
	})

	t.Run("Volume ISCSI create consecutive updates and reload", func(t *testing.T) {
		db := openCryptoTestDB(t, "test-secret-key-that-is-long-enough")
		vol := &database.Volume{
			ID:            "vol-iscsi",
			CapacityBytes: 1024 * 1024,
			Transport: datatypes.NewJSONType(database.VolumeTransport{
				Type: database.VolumeTransportTypeISCSI,
				ISCSI: &database.VolumeTransportISCSI{
					TargetPassword:    "target-secret-1",
					InitiatorPassword: "initiator-secret-1",
				},
			}),
		}
		shallowTransport := vol.Transport.Data()

		require.NoError(t, db.Create(vol).Error)
		assert.Equal(t, "target-secret-1", vol.Transport.Data().ISCSI.TargetPassword)
		assert.Equal(t, "initiator-secret-1", vol.Transport.Data().ISCSI.InitiatorPassword)
		assert.Equal(t, "target-secret-1", shallowTransport.ISCSI.TargetPassword)

		var rawTransport string
		require.NoError(t, db.Raw("SELECT transport FROM volumes WHERE id = ?", "vol-iscsi").Scan(&rawTransport).Error)
		assert.NotContains(t, rawTransport, "target-secret-1")
		assert.NotContains(t, rawTransport, "initiator-secret-1")

		iscsi := *vol.Transport.Data().ISCSI
		iscsi.TargetPassword = "target-secret-2"
		iscsi.InitiatorPassword = "initiator-secret-2"
		vol.Transport = datatypes.NewJSONType(database.VolumeTransport{
			Type:  database.VolumeTransportTypeISCSI,
			ISCSI: &iscsi,
		})
		shallowUpdated := vol.Transport.Data()
		rows, err := gorm.G[*database.Volume](db).Select("*").Omit("create_time").Updates(ctx, vol) //nolint:unqueryvet // GORM Select("*") includes zero-value fields in UPDATE.
		require.NoError(t, err)
		assert.Equal(t, 1, rows)
		assert.Equal(t, "target-secret-2", vol.Transport.Data().ISCSI.TargetPassword)
		assert.Equal(t, "initiator-secret-2", vol.Transport.Data().ISCSI.InitiatorPassword)
		assert.Equal(t, "target-secret-2", shallowUpdated.ISCSI.TargetPassword)
		assert.Equal(t, "initiator-secret-2", shallowUpdated.ISCSI.InitiatorPassword)

		require.NoError(t, db.Raw("SELECT transport FROM volumes WHERE id = ?", "vol-iscsi").Scan(&rawTransport).Error)
		assert.NotContains(t, rawTransport, "target-secret-2")
		assert.NotContains(t, rawTransport, "initiator-secret-2")

		var retrieved database.Volume
		require.NoError(t, db.First(&retrieved, "id = ?", "vol-iscsi").Error)
		assert.Equal(t, "target-secret-2", retrieved.Transport.Data().ISCSI.TargetPassword)
		assert.Equal(t, "initiator-secret-2", retrieved.Transport.Data().ISCSI.InitiatorPassword)

		iscsi2 := *retrieved.Transport.Data().ISCSI
		iscsi2.TargetPassword = "target-secret-3"
		retrieved.Transport = datatypes.NewJSONType(database.VolumeTransport{
			Type:  database.VolumeTransportTypeISCSI,
			ISCSI: &iscsi2,
		})
		shallowSaved := retrieved.Transport.Data()
		require.NoError(t, db.Save(&retrieved).Error)
		assert.Equal(t, "target-secret-3", retrieved.Transport.Data().ISCSI.TargetPassword)
		assert.Equal(t, "initiator-secret-2", retrieved.Transport.Data().ISCSI.InitiatorPassword)
		assert.Equal(t, "target-secret-3", shallowSaved.ISCSI.TargetPassword)
		assert.Equal(t, "initiator-secret-2", shallowSaved.ISCSI.InitiatorPassword)

		var reloaded database.Volume
		require.NoError(t, db.First(&reloaded, "id = ?", "vol-iscsi").Error)
		assert.Equal(t, "target-secret-3", reloaded.Transport.Data().ISCSI.TargetPassword)
		assert.Equal(t, "initiator-secret-2", reloaded.Transport.Data().ISCSI.InitiatorPassword)

		require.NoError(t, db.Raw("SELECT transport FROM volumes WHERE id = ?", "vol-iscsi").Scan(&rawTransport).Error)
		assert.NotContains(t, rawTransport, "target-secret-3")
		assert.NotContains(t, rawTransport, "initiator-secret-2")
	})

	t.Run("Volume NVMEOF create consecutive updates and reload", func(t *testing.T) {
		db := openCryptoTestDB(t, "test-secret-key-that-is-long-enough")
		vol := &database.Volume{
			ID:            "vol-nvme",
			CapacityBytes: 1024 * 1024,
			Transport: datatypes.NewJSONType(database.VolumeTransport{
				Type: database.VolumeTransportTypeNVMEOF_TCP,
				NVMEOF: &database.VolumeTransportNVMEOF{
					TargetPassword:    "nvme-target-1",
					InitiatorPassword: "nvme-init-1",
				},
			}),
		}
		shallowTransport := vol.Transport.Data()

		require.NoError(t, db.Create(vol).Error)
		assert.Equal(t, "nvme-target-1", vol.Transport.Data().NVMEOF.TargetPassword)
		assert.Equal(t, "nvme-init-1", vol.Transport.Data().NVMEOF.InitiatorPassword)
		assert.Equal(t, "nvme-target-1", shallowTransport.NVMEOF.TargetPassword)
		assert.Equal(t, "nvme-init-1", shallowTransport.NVMEOF.InitiatorPassword)

		var rawTransport string
		require.NoError(t, db.Raw("SELECT transport FROM volumes WHERE id = ?", "vol-nvme").Scan(&rawTransport).Error)
		assert.NotContains(t, rawTransport, "nvme-target-1")
		assert.NotContains(t, rawTransport, "nvme-init-1")

		nvme := *vol.Transport.Data().NVMEOF
		nvme.TargetPassword = "nvme-target-2"
		nvme.InitiatorPassword = "nvme-init-2"
		vol.Transport = datatypes.NewJSONType(database.VolumeTransport{
			Type:   database.VolumeTransportTypeNVMEOF_TCP,
			NVMEOF: &nvme,
		})
		shallowUpdated := vol.Transport.Data()
		rows, err := gorm.G[*database.Volume](db).Select("*").Omit("create_time").Updates(ctx, vol) //nolint:unqueryvet // GORM Select("*") includes zero-value fields in UPDATE.
		require.NoError(t, err)
		assert.Equal(t, 1, rows)
		assert.Equal(t, "nvme-target-2", vol.Transport.Data().NVMEOF.TargetPassword)
		assert.Equal(t, "nvme-init-2", vol.Transport.Data().NVMEOF.InitiatorPassword)
		assert.Equal(t, "nvme-target-2", shallowUpdated.NVMEOF.TargetPassword)
		assert.Equal(t, "nvme-init-2", shallowUpdated.NVMEOF.InitiatorPassword)

		var retrieved database.Volume
		require.NoError(t, db.First(&retrieved, "id = ?", "vol-nvme").Error)
		assert.Equal(t, "nvme-target-2", retrieved.Transport.Data().NVMEOF.TargetPassword)
		assert.Equal(t, "nvme-init-2", retrieved.Transport.Data().NVMEOF.InitiatorPassword)

		require.NoError(t, db.Raw("SELECT transport FROM volumes WHERE id = ?", "vol-nvme").Scan(&rawTransport).Error)
		assert.NotContains(t, rawTransport, "nvme-target-2")
		assert.NotContains(t, rawTransport, "nvme-init-2")

		nvme2 := *retrieved.Transport.Data().NVMEOF
		nvme2.TargetPassword = "nvme-target-3"
		retrieved.Transport = datatypes.NewJSONType(database.VolumeTransport{
			Type:   database.VolumeTransportTypeNVMEOF_TCP,
			NVMEOF: &nvme2,
		})
		shallowSaved := retrieved.Transport.Data()
		require.NoError(t, db.Save(&retrieved).Error)
		assert.Equal(t, "nvme-target-3", retrieved.Transport.Data().NVMEOF.TargetPassword)
		assert.Equal(t, "nvme-init-2", retrieved.Transport.Data().NVMEOF.InitiatorPassword)
		assert.Equal(t, "nvme-target-3", shallowSaved.NVMEOF.TargetPassword)
		assert.Equal(t, "nvme-init-2", shallowSaved.NVMEOF.InitiatorPassword)

		var reloaded database.Volume
		require.NoError(t, db.First(&reloaded, "id = ?", "vol-nvme").Error)
		assert.Equal(t, "nvme-target-3", reloaded.Transport.Data().NVMEOF.TargetPassword)
		assert.Equal(t, "nvme-init-2", reloaded.Transport.Data().NVMEOF.InitiatorPassword)

		require.NoError(t, db.Raw("SELECT transport FROM volumes WHERE id = ?", "vol-nvme").Scan(&rawTransport).Error)
		assert.NotContains(t, rawTransport, "nvme-target-3")
		assert.NotContains(t, rawTransport, "nvme-init-2")
	})

	t.Run("Atomic staging leaves valid field unmutated on partial failure", func(t *testing.T) {
		db := openCryptoTestDB(t, "test-secret-key-that-is-long-enough")
		host := &database.Host{
			ID:  "host-atomic",
			Key: "valid-key",
			Connection: datatypes.NewJSONType(database.HostConnection{
				Type: database.HostConnectionTypeRemote,
				Remote: &database.HostConnectionRemote{
					Password: "valid-password",
				},
			}),
		}
		require.NoError(t, db.Create(host).Error)

		var rawKey string
		require.NoError(t, db.Raw("SELECT key FROM hosts WHERE id = ?", "host-atomic").Scan(&rawKey).Error)
		corruptConn, err := json.Marshal(database.HostConnection{
			Type:   database.HostConnectionTypeRemote,
			Remote: &database.HostConnectionRemote{Password: "not-valid-base64!!!"},
		})
		require.NoError(t, err)
		require.NoError(t, db.Exec("UPDATE hosts SET connection = ? WHERE id = ?", string(corruptConn), "host-atomic").Error)

		var retrieved database.Host
		err = db.First(&retrieved, "id = ?", "host-atomic").Error
		require.Error(t, err)
		assert.Equal(t, rawKey, retrieved.Key)

		vol := &database.Volume{
			ID:            "vol-atomic",
			CapacityBytes: 1024 * 1024,
			Transport: datatypes.NewJSONType(database.VolumeTransport{
				Type: database.VolumeTransportTypeISCSI,
				ISCSI: &database.VolumeTransportISCSI{
					TargetPassword:    "target-valid",
					InitiatorPassword: "init-valid",
				},
			}),
		}
		require.NoError(t, db.Create(vol).Error)

		var rawTransport string
		require.NoError(t, db.Raw("SELECT transport FROM volumes WHERE id = ?", "vol-atomic").Scan(&rawTransport).Error)
		var decoded database.VolumeTransport
		require.NoError(t, json.Unmarshal([]byte(rawTransport), &decoded))
		validTargetCipher := decoded.ISCSI.TargetPassword
		decoded.ISCSI.InitiatorPassword = "not-valid-base64!!!"
		corruptTransport, err := json.Marshal(decoded)
		require.NoError(t, err)
		require.NoError(t, db.Exec("UPDATE volumes SET transport = ? WHERE id = ?", string(corruptTransport), "vol-atomic").Error)

		var retrievedVol database.Volume
		err = db.First(&retrievedVol, "id = ?", "vol-atomic").Error
		require.Error(t, err)
		assert.Equal(t, validTargetCipher, retrievedVol.Transport.Data().ISCSI.TargetPassword)
	})
}

func TestCryptoIsolationAndInitContract(t *testing.T) {
	t.Run("Multi-DB isolation and unencrypted DB", func(t *testing.T) {
		dbA := openCryptoTestDB(t, "secret-for-db-a")
		dbB := openCryptoTestDB(t, "secret-for-db-b")
		dbPlain := openCryptoTestDB(t, "")

		hostA := &database.Host{ID: "h1", Key: "alpha"}
		hostB := &database.Host{ID: "h1", Key: "beta"}
		hostPlain := &database.Host{ID: "h1", Key: "gamma"}
		require.NoError(t, dbA.Create(hostA).Error)
		require.NoError(t, dbB.Create(hostB).Error)
		require.NoError(t, dbPlain.Create(hostPlain).Error)

		var rawA, rawB, rawPlain string
		require.NoError(t, dbA.Raw("SELECT key FROM hosts WHERE id = 'h1'").Scan(&rawA).Error)
		require.NoError(t, dbB.Raw("SELECT key FROM hosts WHERE id = 'h1'").Scan(&rawB).Error)
		require.NoError(t, dbPlain.Raw("SELECT key FROM hosts WHERE id = 'h1'").Scan(&rawPlain).Error)
		assert.NotEqual(t, "alpha", rawA)
		assert.NotEqual(t, "beta", rawB)
		assert.Equal(t, "gamma", rawPlain)

		// Copy raw ciphertext from dbA into dbB and confirm dbB cannot decrypt it.
		require.NoError(t, dbB.Exec("UPDATE hosts SET key = ? WHERE id = 'h1'", rawA).Error)
		var wrong database.Host
		require.Error(t, dbB.First(&wrong, "id = 'h1'").Error)

		var gotA database.Host
		require.NoError(t, dbA.First(&gotA, "id = 'h1'").Error)
		assert.Equal(t, "alpha", gotA.Key)
	})

	t.Run("One-time InitCrypto rejects re-initialization and preserves key", func(t *testing.T) {
		db := openCryptoTestDB(t, "initial-secret")
		err := database.InitCrypto(db, "different-secret")
		require.ErrorIs(t, err, gorm.ErrRegistered)

		err = database.InitCrypto(db, "")
		require.ErrorIs(t, err, gorm.ErrRegistered)

		// Original key remains active.
		h := &database.Host{ID: "h-still-encrypted", Key: "my-secret"}
		require.NoError(t, db.Create(h).Error)
		var raw string
		require.NoError(t, db.Raw("SELECT key FROM hosts WHERE id = ?", "h-still-encrypted").Scan(&raw).Error)
		assert.NotEqual(t, "my-secret", raw)

		// Empty secret also registers plugin once and rejects re-init.
		dbPlain := openCryptoTestDB(t, "")
		err = database.InitCrypto(dbPlain, "enable-later")
		require.ErrorIs(t, err, gorm.ErrRegistered)
	})

	t.Run("Short pre-existing encryption salt is rejected", func(t *testing.T) {
		dsn := "file:short_salt_test?mode=memory&cache=shared"
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		require.NoError(t, err)
		sqlDB, err := db.DB()
		require.NoError(t, err)
		sqlDB.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = sqlDB.Close() })

		require.NoError(t, db.AutoMigrate(&database.SystemSetting{}))
		require.NoError(t, db.Create(&database.SystemSetting{
			ID:    database.SystemSettingEncryptionSalt,
			Value: []byte("too-short"),
		}).Error)

		err = database.InitCrypto(db, "valid-secret")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "at least 16 bytes")
	})

	t.Run("Concurrent salt init on file-backed DB converges", func(t *testing.T) {
		ctx := context.Background()
		dbPath := filepath.Join(t.TempDir(), "concurrent.db")

		var conf config.Config
		conf.Database.DSN = dbPath
		conf.Database.EncryptionKey = config.SecretValue("shared-secret")

		var (
			wg   sync.WaitGroup
			dbs  [2]*gorm.DB
			errs [2]error
		)
		start := make(chan struct{})
		for i := range 2 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				dbs[idx], errs[idx] = database.WireDatabase(ctx, conf)
			}(i)
		}
		close(start)
		wg.Wait()

		for i := range 2 {
			require.NoError(t, errs[i])
			sqlDB, err := dbs[i].DB()
			require.NoError(t, err)
			t.Cleanup(func() { _ = sqlDB.Close() })
		}

		var salt0, salt1 database.SystemSetting
		require.NoError(t, dbs[0].First(&salt0, "id = ?", database.SystemSettingEncryptionSalt).Error)
		require.NoError(t, dbs[1].First(&salt1, "id = ?", database.SystemSettingEncryptionSalt).Error)
		assert.Len(t, salt0.Value, 16)
		assert.Equal(t, salt0.Value, salt1.Value)
	})
}
