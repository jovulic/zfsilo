package service_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	zfsilov1 "github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1"
	"github.com/jovulic/zfsilo/app/internal/command"
	"github.com/jovulic/zfsilo/app/internal/config"
	converterimpl "github.com/jovulic/zfsilo/app/internal/converter/impl"
	"github.com/jovulic/zfsilo/app/internal/database"
	"github.com/jovulic/zfsilo/app/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

var serviceTestDBCounter atomic.Int64

func openServiceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	id := serviceTestDBCounter.Add(1)
	name := fmt.Sprintf("%s_%d", strings.ReplaceAll(t.Name(), "/", "_"), id)

	var conf config.Config
	conf.Database.DSN = fmt.Sprintf("file:%s?mode=memory&cache=shared", name)
	conf.Database.EncryptionKey = "service-test-secret"

	db, err := database.WireDatabase(context.Background(), conf)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestHostServicePersistence(t *testing.T) {
	ctx := context.Background()
	db := openServiceTestDB(t)
	svc := service.NewHostService(db, &converterimpl.HostConverterImpl{})

	createResp, err := svc.CreateHost(ctx, connect.NewRequest(&zfsilov1.CreateHostRequest{
		Host: &zfsilov1.Host{
			Id:   "hst_local",
			Name: "hosts/hst_local",
			Connection: &zfsilov1.Host_Connection{
				Type: &zfsilov1.Host_Connection_Local_{
					Local: &zfsilov1.Host_Connection_Local{RunAsRoot: true},
				},
			},
			Role: &zfsilov1.Host_Role{
				Type: &zfsilov1.Host_Role_Server_{
					Server: &zfsilov1.Host_Role_Server{Endpoint: "give"},
				},
			},
			Ids: []string{"iqn.2006-01.org.linux-iscsi.give"},
			Key: "initial-key",
		},
	}))
	require.NoError(t, err)
	require.NotNil(t, createResp.Msg.Host.Connection.GetLocal())
	assert.True(t, createResp.Msg.Host.Connection.GetLocal().RunAsRoot)

	var rawKey string
	require.NoError(t, db.Raw("SELECT key FROM hosts WHERE id = ?", "hst_local").Scan(&rawKey).Error)
	assert.NotEqual(t, "initial-key", rawKey)

	createdTime := createResp.Msg.Host.CreateTime.AsTime()
	time.Sleep(10 * time.Millisecond)

	// Rotate key, then clear Key and Ids while preserving CreateTime and refreshing UpdateTime.
	updatePayload, err := structpb.NewStruct(map[string]any{
		"id":  "hst_local",
		"key": "updated-key",
	})
	require.NoError(t, err)
	updatedResp, err := svc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: updatePayload}))
	require.NoError(t, err)
	assert.Equal(t, "updated-key", updatedResp.Msg.Host.Key)
	assert.True(t, updatedResp.Msg.Host.CreateTime.AsTime().Equal(createdTime))
	assert.True(t, updatedResp.Msg.Host.UpdateTime.AsTime().After(createdTime))

	require.NoError(t, db.Raw("SELECT key FROM hosts WHERE id = ?", "hst_local").Scan(&rawKey).Error)
	assert.NotEqual(t, "updated-key", rawKey)

	clearPayload, err := structpb.NewStruct(map[string]any{
		"id":  "hst_local",
		"key": "",
		"ids": []any{},
	})
	require.NoError(t, err)
	clearedResp, err := svc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: clearPayload}))
	require.NoError(t, err)
	assert.Empty(t, clearedResp.Msg.Host.Key)
	assert.Empty(t, clearedResp.Msg.Host.Ids)

	var reloaded database.Host
	require.NoError(t, db.First(&reloaded, "id = ?", "hst_local").Error)
	assert.Empty(t, reloaded.Key)
	assert.Empty(t, reloaded.Identifiers)
	assert.True(t, reloaded.CreateTime.Equal(createdTime))

	// Missing PK update and delete return NotFound without inserting a row.
	missingPayload, err := structpb.NewStruct(map[string]any{"id": "hst_missing", "key": "nope"})
	require.NoError(t, err)
	_, err = svc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: missingPayload}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	var hostCount int64
	require.NoError(t, db.Model(&database.Host{}).Where("id = ?", "hst_missing").Count(&hostCount).Error)
	assert.Equal(t, int64(0), hostCount)

	_, err = svc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_missing"}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// DeleteHost enforces C-05 when referenced by a Volume.
	require.NoError(t, db.Create(&database.Volume{
		ID:            "vol_ref",
		Name:          "volumes/vol_ref",
		DatasetID:     "tank/vol_ref",
		CapacityBytes: 1024 * 1024,
		ServerHost:    "hosts/hst_local",
	}).Error)
	_, err = svc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_local"}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	require.NoError(t, db.Where("id = ?", "vol_ref").Delete(&database.Volume{}).Error)
	_, err = svc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_local"}))
	require.NoError(t, err)
}

func TestVolumeServicePersistence(t *testing.T) {
	ctx := context.Background()
	db := openServiceTestDB(t)
	svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, command.NewExecutorFactory(), nil)

	t.Run("CreateVolume with nil Struct returns nil optional fields", func(t *testing.T) {
		createResp, err := svc.CreateVolume(ctx, connect.NewRequest(&zfsilov1.CreateVolumeRequest{
			Volume: &zfsilov1.Volume{
				Id:            "vol_init",
				Name:          "volumes/vol_init",
				DatasetId:     "tank/vol_init",
				Mode:          zfsilov1.Volume_MODE_BLOCK,
				CapacityBytes: 1024 * 1024,
				Sparse:        proto.Bool(false),
			},
		}))
		require.NoError(t, err)
		assert.Nil(t, createResp.Msg.Volume.Struct)
		assert.Nil(t, createResp.Msg.Volume.ServerHost)
		assert.Nil(t, createResp.Msg.Volume.ClientHost)
		assert.Nil(t, createResp.Msg.Volume.StagingPath)
		assert.Nil(t, createResp.Msg.Volume.Transport)
		require.NotNil(t, createResp.Msg.Volume.Sparse)
		assert.False(t, *createResp.Msg.Volume.Sparse)

		getResp, err := svc.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: "vol_init"}))
		require.NoError(t, err)
		assert.Nil(t, getResp.Msg.Volume.Struct)
		assert.Nil(t, getResp.Msg.Volume.ServerHost)
		assert.Nil(t, getResp.Msg.Volume.ClientHost)
		assert.Nil(t, getResp.Msg.Volume.StagingPath)
		assert.Nil(t, getResp.Msg.Volume.Transport)
	})

	t.Run("UpdateVolume preserves ISCSI and NVMEOF transport and stores [] for cleared options", func(t *testing.T) {
		cases := []struct {
			name      string
			id        string
			transport database.VolumeTransport
		}{
			{
				name: "ISCSI",
				id:   "vol_upd_iscsi",
				transport: database.VolumeTransport{
					Type: database.VolumeTransportTypeISCSI,
					ISCSI: &database.VolumeTransportISCSI{
						TargetAddress:     "10.0.0.1",
						TargetIQN:         "iqn.2006-01.org.linux-iscsi.give:vol-upd-iscsi",
						TargetPassword:    "iscsi-target-pw",
						InitiatorIQN:      "iqn.2006-01.org.linux-iscsi.take",
						InitiatorPassword: "iscsi-init-pw",
					},
				},
			},
			{
				name: "NVMEOF",
				id:   "vol_upd_nvme",
				transport: database.VolumeTransport{
					Type: database.VolumeTransportTypeNVMEOF_TCP,
					NVMEOF: &database.VolumeTransportNVMEOF{
						TargetAddress:     "10.0.0.2",
						TargetNQN:         "nqn.2014-08.org.nvmexpress:give:vol-upd-nvme",
						TargetPassword:    "nvme-target-pw",
						InitiatorNQN:      "nqn.2014-08.org.nvmexpress:take",
						InitiatorPassword: "nvme-init-pw",
					},
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				vol := &database.Volume{
					ID:            tc.id,
					Name:          "volumes/" + tc.id,
					DatasetID:     "tank/" + tc.id,
					CapacityBytes: 1024 * 1024,
					Status:        database.VolumeStatusINITIAL,
					Options: datatypes.NewJSONType(database.VolumeOptionList{
						{Key: "compression", Value: "lz4"},
					}),
					Transport: datatypes.NewJSONType(tc.transport),
				}
				require.NoError(t, db.Create(vol).Error)

				var beforeUpdate database.Volume
				require.NoError(t, db.First(&beforeUpdate, "id = ?", tc.id).Error)
				time.Sleep(10 * time.Millisecond)

				reqStruct, err := structpb.NewStruct(map[string]any{
					"id":             tc.id,
					"capacity_bytes": float64(2 * 1024 * 1024),
					"struct":         map[string]any{"env": "lab"},
					"options":        []any{},
				})
				require.NoError(t, err)

				// ServerHost is empty so UpdateVolume updates SQLite without executing ZFS CLI commands.
				resp, err := svc.UpdateVolume(ctx, connect.NewRequest(&zfsilov1.UpdateVolumeRequest{Volume: reqStruct}))
				require.NoError(t, err)
				assert.Equal(t, int64(2*1024*1024), resp.Msg.Volume.CapacityBytes)
				assert.Equal(t, "lab", resp.Msg.Volume.Struct.GetFields()["env"].GetStringValue())
				assert.Empty(t, resp.Msg.Volume.Options)
				assert.True(t, resp.Msg.Volume.UpdateTime.AsTime().After(beforeUpdate.UpdateTime))

				var rawOptions, rawTransport string
				require.NoError(t, db.Raw("SELECT options FROM volumes WHERE id = ?", tc.id).Scan(&rawOptions).Error)
				require.NoError(t, db.Raw("SELECT transport FROM volumes WHERE id = ?", tc.id).Scan(&rawTransport).Error)
				assert.Equal(t, "[]", rawOptions)
				if tc.transport.ISCSI != nil {
					assert.NotContains(t, rawTransport, "iscsi-target-pw")
					assert.NotContains(t, rawTransport, "iscsi-init-pw")
				} else {
					assert.NotContains(t, rawTransport, "nvme-target-pw")
					assert.NotContains(t, rawTransport, "nvme-init-pw")
				}

				var reloaded database.Volume
				require.NoError(t, db.First(&reloaded, "id = ?", tc.id).Error)
				assert.Equal(t, tc.transport, reloaded.Transport.Data())
				assert.True(t, reloaded.CreateTime.Equal(beforeUpdate.CreateTime))
			})
		}

		// Missing PK update returns NotFound and inserts zero rows.
		missingStruct, err := structpb.NewStruct(map[string]any{"id": "vol_missing", "capacity_bytes": float64(4096)})
		require.NoError(t, err)
		_, err = svc.UpdateVolume(ctx, connect.NewRequest(&zfsilov1.UpdateVolumeRequest{Volume: missingStruct}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

		var count int64
		require.NoError(t, db.Model(&database.Volume{}).Where("id = ?", "vol_missing").Count(&count).Error)
		assert.Equal(t, int64(0), count)
	})

	t.Run("PublishVolume rejects repinning to a different ServerHost", func(t *testing.T) {
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_pinned",
			Name:          "volumes/vol_pinned",
			DatasetID:     "tank/vol_pinned",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
			ServerHost:    "hosts/hst_give",
		}).Error)

		_, err := svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
			Id:         "vol_pinned",
			ServerHost: "hosts/hst_other",
		}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		assert.Contains(t, err.Error(), "already pinned")
	})

	t.Run("Direct Volume zero-value clearing and missing-PK update", func(t *testing.T) {
		vol := &database.Volume{
			ID:            "vol_clear",
			Name:          "volumes/vol_clear",
			DatasetID:     "tank/vol_clear",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusMOUNTED,
			ServerHost:    "hosts/hst_give",
			ClientHost:    "hosts/hst_take",
			StagingPath:   "/var/lib/kubelet/staging/vol_clear",
			TargetPaths:   datatypes.JSONSlice[string]{"/var/lib/kubelet/pods/p1/vol_clear"},
		}
		require.NoError(t, db.Create(vol).Error)
		createdTime := vol.CreateTime

		vol.ClientHost = ""
		vol.StagingPath = ""
		vol.TargetPaths = datatypes.JSONSlice[string]{}
		vol.Status = database.VolumeStatusPUBLISHED
		rows, err := gorm.G[*database.Volume](db).Select("*").Omit("create_time").Updates(ctx, vol) //nolint:unqueryvet // GORM Select("*") includes zero-value fields in UPDATE.
		require.NoError(t, err)
		assert.Equal(t, 1, rows)

		var reloaded database.Volume
		require.NoError(t, db.First(&reloaded, "id = ?", "vol_clear").Error)
		assert.Equal(t, "hosts/hst_give", reloaded.ServerHost)
		assert.Empty(t, reloaded.ClientHost)
		assert.Empty(t, reloaded.StagingPath)
		assert.Empty(t, reloaded.TargetPaths)
		assert.True(t, reloaded.CreateTime.Equal(createdTime))

		missing := &database.Volume{ID: "vol_does_not_exist", CapacityBytes: 1024}
		rows, err = gorm.G[*database.Volume](db).Select("*").Omit("create_time").Updates(ctx, missing) //nolint:unqueryvet // GORM Select("*") includes zero-value fields in UPDATE.
		require.NoError(t, err)
		assert.Equal(t, 0, rows)
		var count int64
		require.NoError(t, db.Model(&database.Volume{}).Where("id = ?", "vol_does_not_exist").Count(&count).Error)
		assert.Equal(t, int64(0), count)
	})

	t.Run("Transaction-scoped getExecutorForHost succeeds on single-conn in-memory DB", func(t *testing.T) {
		require.NoError(t, db.Create(&database.Host{
			ID:   "hst_give",
			Name: "hosts/hst_give",
			Connection: datatypes.NewJSONType(database.HostConnection{
				Type:  database.HostConnectionTypeLocal,
				Local: &database.HostConnectionLocal{RunAsRoot: false},
			}),
		}).Error)

		sqlDB, err := db.DB()
		require.NoError(t, err)
		assert.Equal(t, 1, sqlDB.Stats().MaxOpenConnections)

		done := make(chan error, 1)
		go func() {
			done <- db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				exec, host, err := svc.GetExecutorForHostForTest(ctx, tx, "hosts/hst_give")
				if err != nil {
					return err
				}
				if exec == nil || host == nil || host.ID != "hst_give" {
					return fmt.Errorf("unexpected lookup result: exec=%v host=%v", exec, host)
				}
				return nil
			})
		}()

		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(3 * time.Second):
			t.Fatal("transaction-scoped getExecutorForHost deadlocked")
		}
	})
}
