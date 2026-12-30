package service_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	zfsilov1 "github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1"
	"github.com/jovulic/zfsilo/app/internal/command"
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
					Status:        database.VolumeStatusPUBLISHED,
					ClientHost:    "hosts/hst_take",
					StagingPath:   "/mnt/stage",
					TargetPaths:   datatypes.JSONSlice[string]{"/mnt/pod"},
					Options: datatypes.NewJSONType(database.VolumeOptionList{
						{Key: "compression", Value: "lz4"},
					}),
					Transport: datatypes.NewJSONType(tc.transport),
				}
				require.NoError(t, db.Create(vol).Error)

				var beforeUpdate database.Volume
				require.NoError(t, db.First(&beforeUpdate, "id = ?", tc.id).Error)
				var rawTransportBefore string
				require.NoError(t, db.Raw("SELECT transport FROM volumes WHERE id = ?", tc.id).Scan(&rawTransportBefore).Error)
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

				var rawOptions, rawTransportAfter string
				require.NoError(t, db.Raw("SELECT options FROM volumes WHERE id = ?", tc.id).Scan(&rawOptions).Error)
				require.NoError(t, db.Raw("SELECT transport FROM volumes WHERE id = ?", tc.id).Scan(&rawTransportAfter).Error)
				assert.Equal(t, "[]", rawOptions)
				assert.Equal(t, rawTransportBefore, rawTransportAfter)
				if tc.transport.ISCSI != nil {
					assert.NotContains(t, rawTransportAfter, "iscsi-target-pw")
					assert.NotContains(t, rawTransportAfter, "iscsi-init-pw")
				} else {
					assert.NotContains(t, rawTransportAfter, "nvme-target-pw")
					assert.NotContains(t, rawTransportAfter, "nvme-init-pw")
				}

				var reloaded database.Volume
				require.NoError(t, db.First(&reloaded, "id = ?", tc.id).Error)
				assert.Equal(t, tc.transport, reloaded.Transport.Data())
				assert.True(t, reloaded.CreateTime.Equal(beforeUpdate.CreateTime))
				assert.True(t, resp.Msg.Volume.UpdateTime.AsTime().Equal(reloaded.UpdateTime))
				assert.Equal(t, database.VolumeStatusPUBLISHED, reloaded.Status)
				assert.Empty(t, reloaded.ServerHost)
				assert.Equal(t, "hosts/hst_take", reloaded.ClientHost)
				assert.Equal(t, "/mnt/stage", reloaded.StagingPath)
				assert.Equal(t, datatypes.JSONSlice[string]{"/mnt/pod"}, reloaded.TargetPaths)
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

	t.Run("UnpublishVolume keeps ServerHost pinned and clears Transport and Status", func(t *testing.T) {
		subDB := openServiceTestDB(t)
		subSvc := service.NewVolumeService(subDB, &converterimpl.VolumeConverterImpl{}, command.NewExecutorFactory(), nil)

		binDir := t.TempDir()
		stubPath := filepath.Join(binDir, "targetcli")
		require.NoError(t, os.WriteFile(stubPath, []byte("#!/bin/sh\nexit 0\n"), 0o755))
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		require.NoError(t, subDB.Create(&database.Host{
			ID:          "hst_give",
			Name:        "hosts/hst_give",
			Identifiers: datatypes.NewJSONSlice([]string{"iqn.2006-01.org.linux-iscsi.give"}),
			Role: datatypes.NewJSONType(database.HostRole{
				Type:   database.HostRoleTypeServer,
				Server: &database.HostRoleServer{Endpoint: "10.0.0.1"},
			}),
			Connection: datatypes.NewJSONType(database.HostConnection{
				Type:  database.HostConnectionTypeLocal,
				Local: &database.HostConnectionLocal{RunAsRoot: false},
			}),
		}).Error)

		require.NoError(t, subDB.Create(&database.Volume{
			ID:            "vol_unpub",
			Name:          "volumes/vol_unpub",
			DatasetID:     "tank/vol_unpub",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusPUBLISHED,
			ServerHost:    "hosts/hst_give",
			Transport: datatypes.NewJSONType(database.VolumeTransport{
				Type: database.VolumeTransportTypeISCSI,
				ISCSI: &database.VolumeTransportISCSI{
					TargetAddress:  "10.0.0.1",
					TargetIQN:      "iqn.2006-01.org.linux-iscsi.give:vol_unpub",
					TargetPassword: "target-password",
				},
			}),
		}).Error)

		resp, err := subSvc.UnpublishVolume(ctx, connect.NewRequest(&zfsilov1.UnpublishVolumeRequest{
			Id: "vol_unpub",
		}))
		require.NoError(t, err)
		assert.Equal(t, zfsilov1.Volume_STATUS_INITIAL, resp.Msg.Volume.Status)
		assert.Nil(t, resp.Msg.Volume.Transport)
		require.NotNil(t, resp.Msg.Volume.ServerHost)
		assert.Equal(t, "hosts/hst_give", *resp.Msg.Volume.ServerHost)

		var reloaded database.Volume
		require.NoError(t, subDB.First(&reloaded, "id = ?", "vol_unpub").Error)
		assert.Equal(t, database.VolumeStatusINITIAL, reloaded.Status)
		assert.Equal(t, database.VolumeTransportTypeUNSPECIFIED, reloaded.Transport.Data().Type)
		assert.Equal(t, "hosts/hst_give", reloaded.ServerHost)

		_, err = subSvc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
			Id:         "vol_unpub",
			ServerHost: "hosts/hst_other",
		}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		assert.Contains(t, err.Error(), "already pinned")
	})

	t.Run("UnstageVolume preserves CodeNotFound when ClientHost is missing", func(t *testing.T) {
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_unstage_missing_client",
			Name:          "volumes/vol_unstage_missing_client",
			DatasetID:     "tank/vol_unstage_missing_client",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusSTAGED,
			ServerHost:    "hosts/hst_give",
			ClientHost:    "hosts/hst_missing_client",
			StagingPath:   "/mnt/stage",
		}).Error)

		_, err := svc.UnstageVolume(ctx, connect.NewRequest(&zfsilov1.UnstageVolumeRequest{
			Id: "vol_unstage_missing_client",
		}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	})

	t.Run("DeleteVolume succeeds on INITIAL Volume with corrupt transport ciphertext", func(t *testing.T) {
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_corrupt_del",
			Name:          "volumes/vol_corrupt_del",
			DatasetID:     "tank/vol_corrupt_del",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
		}).Error)
		require.NoError(t, db.Exec(
			"UPDATE volumes SET transport = ? WHERE id = ?",
			`{"type":"ISCSI","iscsi":{"target_password":"not-valid-base64!!!"}}`,
			"vol_corrupt_del",
		).Error)

		_, err := svc.DeleteVolume(ctx, connect.NewRequest(&zfsilov1.DeleteVolumeRequest{
			Id: "vol_corrupt_del",
		}))
		require.NoError(t, err)

		var count int64
		require.NoError(t, db.Model(&database.Volume{}).Where("id = ?", "vol_corrupt_del").Count(&count).Error)
		assert.Equal(t, int64(0), count)
	})
}
