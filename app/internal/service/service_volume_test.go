package service_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	libcommand "github.com/jovulic/zfsilo/lib/command"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

type funcExecutor struct {
	fn func(ctx context.Context, cmd string) (*libcommand.CommandResult, error)
}

func (f funcExecutor) Exec(ctx context.Context, cmd string) (*libcommand.CommandResult, error) {
	return f.fn(ctx, cmd)
}

type mockExecutorBuilder struct {
	build func(host *database.Host) (libcommand.Executor, error)
}

func (m mockExecutorBuilder) BuildExecutor(host *database.Host) (libcommand.Executor, error) {
	return m.build(host)
}

func openFileServiceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	var conf config.Config
	conf.Database.DSN = filepath.Join(t.TempDir(), "service.db")
	conf.Database.EncryptionKey = "service-test-secret"

	db, err := database.WireDatabase(context.Background(), conf)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func seedServerAndClientHosts(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Create(&database.Host{
		ID:          "hst_give",
		Name:        "hosts/hst_give",
		Identifiers: datatypes.NewJSONSlice([]string{"iqn.2006-01.org.linux-iscsi.give", "nqn.2014-08.org.nvmexpress:give"}),
		Key:         "server-key",
		Role: datatypes.NewJSONType(database.HostRole{
			Type:   database.HostRoleTypeServer,
			Server: &database.HostRoleServer{Endpoint: "10.0.0.1"},
		}),
		Connection: datatypes.NewJSONType(database.HostConnection{
			Type:  database.HostConnectionTypeLocal,
			Local: &database.HostConnectionLocal{},
		}),
	}).Error)
	require.NoError(t, db.Create(&database.Host{
		ID:          "hst_take",
		Name:        "hosts/hst_take",
		Identifiers: datatypes.NewJSONSlice([]string{"iqn.2006-01.org.linux-iscsi.take", "nqn.2014-08.org.nvmexpress:take"}),
		Key:         "client-key",
		Role: datatypes.NewJSONType(database.HostRole{
			Type:   database.HostRoleTypeClient,
			Client: &database.HostRoleClient{},
		}),
		Connection: datatypes.NewJSONType(database.HostConnection{
			Type:  database.HostConnectionTypeLocal,
			Local: &database.HostConnectionLocal{},
		}),
	}).Error)
}

func exitResult(code int) (*libcommand.CommandResult, error) {
	res := &libcommand.CommandResult{ExitCode: code}
	if code != 0 {
		return res, fmt.Errorf("exit status %d", code)
	}
	return res, nil
}

func zfsNotFoundResult() (*libcommand.CommandResult, error) {
	return &libcommand.CommandResult{
		ExitCode: 1,
		Stderr:   "cannot open 'tank/vol': dataset does not exist\n",
	}, errors.New("exit status 1")
}

func TestVolumeServicePersistence(t *testing.T) {
	ctx := context.Background()
	db := openServiceTestDB(t)
	svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, command.NewExecutorFactory(), nil, nil)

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

	t.Run("PublishVolume pin transaction succeeds on single-conn in-memory DB", func(t *testing.T) {
		require.NoError(t, db.Create(&database.Host{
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
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_pin_mem",
			Name:          "volumes/vol_pin_mem",
			DatasetID:     "tank/vol_pin_mem",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
		}).Error)

		sqlDB, err := db.DB()
		require.NoError(t, err)
		assert.Equal(t, 1, sqlDB.Stats().MaxOpenConnections)

		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "zfs list") || strings.Contains(cmd, "test -d") {
						return exitResult(0)
					}
					return exitResult(0)
				}}, nil
			},
		}
		pubSvc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)

		done := make(chan error, 1)
		go func() {
			_, pubErr := pubSvc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
				Id:         "vol_pin_mem",
				ServerHost: "hosts/hst_give",
				Transport:  zfsilov1.Volume_TRANSPORT_ISCSI,
			}))
			done <- pubErr
		}()

		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(3 * time.Second):
			t.Fatal("PublishVolume pin transaction deadlocked on single-conn in-memory DB")
		}
	})

	t.Run("UnpublishVolume keeps ServerHost pinned and clears Transport and Status", func(t *testing.T) {
		subDB := openServiceTestDB(t)
		subSvc := service.NewVolumeService(subDB, &converterimpl.VolumeConverterImpl{}, command.NewExecutorFactory(), nil, nil)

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

func TestVolumeServiceLifecycleAndConcurrency(t *testing.T) {
	ctx := context.Background()

	t.Run("concurrent Volume B read/write proceeds during blocked Volume A OS call", func(t *testing.T) {
		for _, dbCase := range []struct {
			name string
			open func(t *testing.T) *gorm.DB
		}{
			{name: "in-memory single-conn", open: openServiceTestDB},
			{name: "file-backed", open: openFileServiceTestDB},
		} {
			t.Run(dbCase.name, func(t *testing.T) {
				db := dbCase.open(t)
				seedServerAndClientHosts(t, db)

				require.NoError(t, db.Create(&database.Volume{
					ID:            "vol_a",
					Name:          "volumes/vol_a",
					DatasetID:     "tank/vol_a",
					CapacityBytes: 1024 * 1024,
					Status:        database.VolumeStatusINITIAL,
					ServerHost:    "hosts/hst_give",
				}).Error)
				require.NoError(t, db.Create(&database.Volume{
					ID:            "vol_b",
					Name:          "volumes/vol_b",
					DatasetID:     "tank/vol_b",
					CapacityBytes: 1024 * 1024,
					Status:        database.VolumeStatusINITIAL,
				}).Error)

				enteredOS := make(chan struct{})
				releaseOS := make(chan struct{})
				var once sync.Once
				builder := mockExecutorBuilder{
					build: func(_ *database.Host) (libcommand.Executor, error) {
						return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
							if strings.Contains(cmd, "zfs list") {
								return zfsNotFoundResult()
							}
							if strings.Contains(cmd, "zfs create") {
								once.Do(func() { close(enteredOS) })
								<-releaseOS
								return exitResult(0)
							}
							if strings.Contains(cmd, "test -d") {
								return exitResult(1)
							}
							return exitResult(0)
						}}, nil
					},
				}

				svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)

				pubDone := make(chan error, 1)
				go func() {
					_, err := svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
						Id:         "vol_a",
						ServerHost: "hosts/hst_give",
						Transport:  zfsilov1.Volume_TRANSPORT_ISCSI,
					}))
					pubDone <- err
				}()

				<-enteredOS

				// Volume B read and write must complete while Volume A is blocked in OS execution.
				updPayload, err := structpb.NewStruct(map[string]any{
					"id":             "vol_b",
					"capacity_bytes": float64(2 * 1024 * 1024),
				})
				require.NoError(t, err)
				_, err = svc.UpdateVolume(ctx, connect.NewRequest(&zfsilov1.UpdateVolumeRequest{Volume: updPayload}))
				require.NoError(t, err)
				gotB, err := svc.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: "vol_b"}))
				require.NoError(t, err)
				assert.Equal(t, int64(2*1024*1024), gotB.Msg.Volume.CapacityBytes)

				// Same-Volume caller 2 waits and cancels cleanly without mutating state.
				waitCtx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
				defer cancel()
				_, err = svc.UnpublishVolume(waitCtx, connect.NewRequest(&zfsilov1.UnpublishVolumeRequest{Id: "vol_a"}))
				require.Error(t, err)
				assert.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err))

				close(releaseOS)
				require.NoError(t, <-pubDone)
			})
		}
	})

	t.Run("DeleteHost rejects in-flight ConnectVolume and Tx 2 aborts run detached cleanup", func(t *testing.T) {
		cases := []struct {
			name         string
			mutateClient func(db *gorm.DB, hostSvc *service.HostService) error
			wantCode     connect.Code
		}{
			{
				name: "client update_time changed",
				mutateClient: func(_ *gorm.DB, hostSvc *service.HostService) error {
					time.Sleep(10 * time.Millisecond)
					payload, err := structpb.NewStruct(map[string]any{
						"id":  "hst_take",
						"key": "rotated-key",
					})
					if err != nil {
						return err
					}
					_, err = hostSvc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: payload}))
					return err
				},
				wantCode: connect.CodeAborted,
			},
			{
				name: "client role changed",
				mutateClient: func(db *gorm.DB, _ *service.HostService) error {
					return db.Model(&database.Host{}).Where("id = ?", "hst_take").Update("role", datatypes.NewJSONType(database.HostRole{
						Type:   database.HostRoleTypeServer,
						Server: &database.HostRoleServer{Endpoint: "10.0.0.9"},
					})).Error
				},
				wantCode: connect.CodeInvalidArgument,
			},
			{
				name: "client deleted directly",
				mutateClient: func(db *gorm.DB, _ *service.HostService) error {
					return db.Where("id = ?", "hst_take").Delete(&database.Host{}).Error
				},
				wantCode: connect.CodeNotFound,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				db := openServiceTestDB(t)
				seedServerAndClientHosts(t, db)
				coord := service.NewHostCoordinator()
				hostSvc := service.NewHostService(db, &converterimpl.HostConverterImpl{}, coord)

				require.NoError(t, db.Create(&database.Volume{
					ID:            "vol_conn_race",
					Name:          "volumes/vol_conn_race",
					DatasetID:     "tank/vol_conn_race",
					CapacityBytes: 1024 * 1024,
					Status:        database.VolumeStatusPUBLISHED,
					ServerHost:    "hosts/hst_give",
					Transport: datatypes.NewJSONType(database.VolumeTransport{
						Type: database.VolumeTransportTypeISCSI,
						ISCSI: &database.VolumeTransportISCSI{
							TargetAddress:  "10.0.0.1",
							TargetIQN:      "iqn.2006-01.org.linux-iscsi.give:vol-conn-race",
							TargetPassword: "server-key",
						},
					}),
				}).Error)

				enteredLogin := make(chan struct{})
				releaseLogin := make(chan struct{})
				var once sync.Once
				var mu sync.Mutex
				var cmds []string

				builder := mockExecutorBuilder{
					build: func(_ *database.Host) (libcommand.Executor, error) {
						return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
							mu.Lock()
							cmds = append(cmds, cmd)
							mu.Unlock()
							if strings.Contains(cmd, "test -d") {
								return exitResult(1)
							}
							if strings.Contains(cmd, "iscsiadm -m session") {
								return exitResult(21)
							}
							if strings.Contains(cmd, "--login") {
								once.Do(func() { close(enteredLogin) })
								<-releaseLogin
								return exitResult(0)
							}
							return exitResult(0)
						}}, nil
					},
				}

				volSvc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, coord)

				connDone := make(chan error, 1)
				go func() {
					_, err := volSvc.ConnectVolume(ctx, connect.NewRequest(&zfsilov1.ConnectVolumeRequest{
						Id:         "vol_conn_race",
						ClientHost: "hosts/hst_take",
					}))
					connDone <- err
				}()

				<-enteredLogin

				// DeleteHost must fail immediately with FailedPrecondition while ConnectVolume is in flight.
				_, err := hostSvc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_take"}))
				require.Error(t, err)
				assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

				require.NoError(t, tc.mutateClient(db, hostSvc))
				close(releaseLogin)

				err = <-connDone
				require.Error(t, err)
				assert.Equal(t, tc.wantCode, connect.CodeOf(err))

				var reloaded database.Volume
				require.NoError(t, db.First(&reloaded, "id = ?", "vol_conn_race").Error)
				assert.Equal(t, database.VolumeStatusPUBLISHED, reloaded.Status)
				assert.Empty(t, reloaded.ClientHost)

				mu.Lock()
				joined := strings.Join(cmds, "\n")
				mu.Unlock()
				assert.Contains(t, joined, "--logout")
				assert.Contains(t, joined, "delete iqn.2006-01.org.linux-iscsi.take")
			})
		}
	})

	t.Run("detached Tx 2 commits after caller deadline expiry", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_detached",
			Name:          "volumes/vol_detached",
			DatasetID:     "tank/vol_detached",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
			ServerHost:    "hosts/hst_give",
		}).Error)

		reqCtx, cancel := context.WithCancel(ctx)
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "zfs list") {
						return exitResult(0)
					}
					if strings.Contains(cmd, "test -d") {
						return exitResult(1)
					}
					if strings.Contains(cmd, "targetcli") {
						cancel()
						return exitResult(0)
					}
					return exitResult(0)
				}}, nil
			},
		}

		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
		resp, err := svc.PublishVolume(reqCtx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
			Id:         "vol_detached",
			ServerHost: "hosts/hst_give",
			Transport:  zfsilov1.Volume_TRANSPORT_ISCSI,
		}))
		require.NoError(t, err)
		assert.Equal(t, zfsilov1.Volume_STATUS_PUBLISHED, resp.Msg.Volume.Status)

		var reloaded database.Volume
		require.NoError(t, db.First(&reloaded, "id = ?", "vol_detached").Error)
		assert.Equal(t, database.VolumeStatusPUBLISHED, reloaded.Status)
	})

	t.Run("optimistic update_time guard returns Aborted or NotFound in Tx 2", func(t *testing.T) {
		for _, mode := range []string{"modified", "deleted"} {
			t.Run(mode, func(t *testing.T) {
				db := openServiceTestDB(t)
				seedServerAndClientHosts(t, db)
				require.NoError(t, db.Create(&database.Volume{
					ID:            "vol_opt",
					Name:          "volumes/vol_opt",
					DatasetID:     "tank/vol_opt",
					CapacityBytes: 1024 * 1024,
					Status:        database.VolumeStatusPUBLISHED,
					ServerHost:    "hosts/hst_give",
					Transport: datatypes.NewJSONType(database.VolumeTransport{
						Type: database.VolumeTransportTypeISCSI,
						ISCSI: &database.VolumeTransportISCSI{
							TargetAddress: "10.0.0.1",
							TargetIQN:     "iqn.2006-01.org.linux-iscsi.give:vol-opt",
						},
					}),
				}).Error)

				builder := mockExecutorBuilder{
					build: func(_ *database.Host) (libcommand.Executor, error) {
						return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
							if strings.Contains(cmd, "test -d") {
								time.Sleep(10 * time.Millisecond)
								if mode == "modified" {
									require.NoError(t, db.Model(&database.Volume{}).Where("id = ?", "vol_opt").Update("capacity_bytes", 9999999).Error)
								} else {
									require.NoError(t, db.Where("id = ?", "vol_opt").Delete(&database.Volume{}).Error)
								}
								return exitResult(1)
							}
							return exitResult(0)
						}}, nil
					},
				}

				svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
				_, err := svc.UnpublishVolume(ctx, connect.NewRequest(&zfsilov1.UnpublishVolumeRequest{Id: "vol_opt"}))
				require.Error(t, err)
				if mode == "modified" {
					assert.Equal(t, connect.CodeAborted, connect.CodeOf(err))
				} else {
					assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
				}
			})
		}
	})

	t.Run("PublishVolume preflight, pin preservation, confirmed unpin, and ambiguous retention", func(t *testing.T) {
		t.Run("unreachable host leaves ServerHost unpinned", func(t *testing.T) {
			db := openServiceTestDB(t)
			seedServerAndClientHosts(t, db)
			require.NoError(t, db.Create(&database.Volume{
				ID:            "vol_unreach",
				Name:          "volumes/vol_unreach",
				DatasetID:     "tank/vol_unreach",
				CapacityBytes: 1024 * 1024,
				Status:        database.VolumeStatusINITIAL,
				Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeNVMEOF_TCP}),
			}).Error)

			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, _ string) (*libcommand.CommandResult, error) {
						return nil, errors.New("ssh dial failed")
					}}, nil
				},
			}
			svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
			_, err := svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
				Id:         "vol_unreach",
				ServerHost: "hosts/hst_give",
			}))
			require.Error(t, err)
			assert.Equal(t, connect.CodeInternal, connect.CodeOf(err))

			var reloaded database.Volume
			require.NoError(t, db.First(&reloaded, "id = ?", "vol_unreach").Error)
			assert.Empty(t, reloaded.ServerHost)
			assert.Equal(t, database.VolumeTransportTypeNVMEOF_TCP, reloaded.Transport.Data().Type)
		})

		t.Run("confirmed absence after zfs create failure unpins ServerHost and preserves Transport", func(t *testing.T) {
			db := openServiceTestDB(t)
			seedServerAndClientHosts(t, db)
			require.NoError(t, db.Create(&database.Volume{
				ID:            "vol_unpin",
				Name:          "volumes/vol_unpin",
				DatasetID:     "tank/vol_unpin",
				CapacityBytes: 1024 * 1024,
				Status:        database.VolumeStatusINITIAL,
				Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeNVMEOF_TCP}),
			}).Error)

			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						if strings.Contains(cmd, "zfs list") {
							return zfsNotFoundResult()
						}
						if strings.Contains(cmd, "zfs create") {
							return &libcommand.CommandResult{ExitCode: 1, Stderr: "invalid option"}, errors.New("exit 1")
						}
						return exitResult(0)
					}}, nil
				},
			}
			svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
			_, err := svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
				Id:         "vol_unpin",
				ServerHost: "hosts/hst_give",
			}))
			require.Error(t, err)

			var reloaded database.Volume
			require.NoError(t, db.First(&reloaded, "id = ?", "vol_unpin").Error)
			assert.Empty(t, reloaded.ServerHost)
			assert.Equal(t, database.VolumeTransportTypeNVMEOF_TCP, reloaded.Transport.Data().Type)
		})

		t.Run("ambiguous failure retains pin and TRANSPORT_UNSPECIFIED retry preserves NVMEOF_TCP", func(t *testing.T) {
			db := openServiceTestDB(t)
			seedServerAndClientHosts(t, db)
			require.NoError(t, db.Create(&database.Volume{
				ID:            "vol_ambig",
				Name:          "volumes/vol_ambig",
				DatasetID:     "tank/vol_ambig",
				CapacityBytes: 1024 * 1024,
				Status:        database.VolumeStatusINITIAL,
				Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeNVMEOF_TCP}),
			}).Error)

			failCreate := true
			zfsListCalls := 0
			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						if strings.Contains(cmd, "zfs list") {
							zfsListCalls++
							if zfsListCalls == 1 {
								return zfsNotFoundResult()
							}
							if failCreate {
								// Ambiguous follow-up probe failure -> retain pin.
								return nil, errors.New("connection reset")
							}
							return exitResult(0)
						}
						if strings.Contains(cmd, "zfs create") && failCreate {
							return nil, errors.New("ssh dropped mid-command")
						}
						if strings.Contains(cmd, "test -d") {
							return exitResult(1)
						}
						return exitResult(0)
					}}, nil
				},
			}
			svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
			_, err := svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
				Id:         "vol_ambig",
				ServerHost: "hosts/hst_give",
			}))
			require.Error(t, err)

			var afterFail database.Volume
			require.NoError(t, db.First(&afterFail, "id = ?", "vol_ambig").Error)
			assert.Equal(t, "hosts/hst_give", afterFail.ServerHost)
			assert.Equal(t, database.VolumeTransportTypeNVMEOF_TCP, afterFail.Transport.Data().Type)

			failCreate = false
			resp, err := svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
				Id:         "vol_ambig",
				ServerHost: "hosts/hst_give",
				Transport:  zfsilov1.Volume_TRANSPORT_UNSPECIFIED,
			}))
			require.NoError(t, err)
			assert.Equal(t, zfsilov1.Volume_TRANSPORT_NVMEOF_TCP, *resp.Msg.Volume.Transport)
		})
	})

	t.Run("check-before-mutate idempotency across OS steps", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		var cmds []string
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					cmds = append(cmds, cmd)
					switch {
					case strings.Contains(cmd, "zfs list"):
						return exitResult(0)
					case strings.Contains(cmd, "test -d"):
						return exitResult(0)
					case strings.Contains(cmd, "iscsiadm -m session"):
						return &libcommand.CommandResult{Stdout: "tcp: [1] 10.0.0.1:3260,1 iqn.2006-01.org.linux-iscsi.give:vol-idem\n"}, nil
					case strings.Contains(cmd, "mountpoint -q"):
						return exitResult(0)
					default:
						return exitResult(0)
					}
				}}, nil
			},
		}
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)

		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_idem",
			Name:          "volumes/vol_idem",
			DatasetID:     "tank/vol_idem",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
			ServerHost:    "hosts/hst_give",
		}).Error)

		_, err := svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
			Id:         "vol_idem",
			ServerHost: "hosts/hst_give",
			Transport:  zfsilov1.Volume_TRANSPORT_ISCSI,
		}))
		require.NoError(t, err)
		assert.NotContains(t, strings.Join(cmds, "\n"), "targetcli")

		cmds = nil
		_, err = svc.ConnectVolume(ctx, connect.NewRequest(&zfsilov1.ConnectVolumeRequest{
			Id:         "vol_idem",
			ClientHost: "hosts/hst_take",
		}))
		require.NoError(t, err)
		assert.NotContains(t, strings.Join(cmds, "\n"), "targetcli")
		assert.NotContains(t, strings.Join(cmds, "\n"), "--login")

		cmds = nil
		_, err = svc.StageVolume(ctx, connect.NewRequest(&zfsilov1.StageVolumeRequest{
			Id:          "vol_idem",
			StagingPath: "/mnt/stage",
		}))
		require.NoError(t, err)
		assert.NotContains(t, strings.Join(cmds, "\n"), "mkfs")
		assert.NotContains(t, strings.Join(cmds, "\n"), "mount ")

		cmds = nil
		_, err = svc.MountVolume(ctx, connect.NewRequest(&zfsilov1.MountVolumeRequest{
			Id:        "vol_idem",
			MountPath: "/mnt/pod",
		}))
		require.NoError(t, err)
		assert.NotContains(t, strings.Join(cmds, "\n"), "mkdir")
		assert.NotContains(t, strings.Join(cmds, "\n"), "mount ")
	})

	t.Run("DeleteVolume uses narrow non-secret Select for pinned Volume with corrupt ciphertext", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_corrupt_pinned",
			Name:          "volumes/vol_corrupt_pinned",
			DatasetID:     "tank/vol_corrupt_pinned",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
			ServerHost:    "hosts/hst_give",
		}).Error)
		require.NoError(t, db.Exec(
			"UPDATE volumes SET transport = ? WHERE id = ?",
			`{"type":"ISCSI","iscsi":{"target_password":"not-valid-base64!!!"}}`,
			"vol_corrupt_pinned",
		).Error)

		var destroyed bool
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "zfs destroy") {
						destroyed = true
					}
					return exitResult(0)
				}}, nil
			},
		}
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
		_, err := svc.DeleteVolume(ctx, connect.NewRequest(&zfsilov1.DeleteVolumeRequest{Id: "vol_corrupt_pinned"}))
		require.NoError(t, err)
		assert.True(t, destroyed)

		var count int64
		require.NoError(t, db.Model(&database.Volume{}).Where("id = ?", "vol_corrupt_pinned").Count(&count).Error)
		assert.Equal(t, int64(0), count)
	})

	t.Run("UpdateVolume skips zfs set on INITIAL pinned Volume when Zvol is absent", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_upd_init",
			Name:          "volumes/vol_upd_init",
			DatasetID:     "tank/vol_upd_init",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
			ServerHost:    "hosts/hst_give",
		}).Error)

		zvolExists := false
		setCalled := false
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "zfs list") {
						if zvolExists {
							return exitResult(0)
						}
						return zfsNotFoundResult()
					}
					if strings.Contains(cmd, "zfs set") {
						setCalled = true
					}
					return exitResult(0)
				}}, nil
			},
		}
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
		payload, err := structpb.NewStruct(map[string]any{"id": "vol_upd_init", "capacity_bytes": float64(2 * 1024 * 1024)})
		require.NoError(t, err)
		_, err = svc.UpdateVolume(ctx, connect.NewRequest(&zfsilov1.UpdateVolumeRequest{Volume: payload}))
		require.NoError(t, err)
		assert.False(t, setCalled)

		zvolExists = true
		_, err = svc.UpdateVolume(ctx, connect.NewRequest(&zfsilov1.UpdateVolumeRequest{Volume: payload}))
		require.NoError(t, err)
		assert.True(t, setCalled)
	})

	t.Run("CreateVolume clears lifecycle fields while preserving Transport", func(t *testing.T) {
		db := openServiceTestDB(t)
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, mockExecutorBuilder{}, nil, nil)
		resp, err := svc.CreateVolume(ctx, connect.NewRequest(&zfsilov1.CreateVolumeRequest{
			Volume: &zfsilov1.Volume{
				Id:            "vol_sanitize",
				Name:          "volumes/vol_sanitize",
				DatasetId:     "tank/vol_sanitize",
				Mode:          zfsilov1.Volume_MODE_BLOCK,
				CapacityBytes: 1024 * 1024,
				Status:        zfsilov1.Volume_STATUS_MOUNTED,
				ServerHost:    proto.String("hosts/hst_evil"),
				ClientHost:    proto.String("hosts/hst_evil"),
				StagingPath:   proto.String("/mnt/evil"),
				TargetPaths:   []string{"/mnt/pod"},
				Transport:     zfsilov1.Volume_TRANSPORT_NVMEOF_TCP.Enum(),
			},
		}))
		require.NoError(t, err)
		assert.Equal(t, zfsilov1.Volume_STATUS_INITIAL, resp.Msg.Volume.Status)
		assert.Nil(t, resp.Msg.Volume.ServerHost)
		assert.Nil(t, resp.Msg.Volume.ClientHost)
		assert.Nil(t, resp.Msg.Volume.StagingPath)
		assert.Empty(t, resp.Msg.Volume.TargetPaths)
		require.NotNil(t, resp.Msg.Volume.Transport)
		assert.Equal(t, zfsilov1.Volume_TRANSPORT_NVMEOF_TCP, *resp.Msg.Volume.Transport)
	})

	t.Run("path.Clean normalization and invalid state transitions", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, _ string) (*libcommand.CommandResult, error) {
					return exitResult(0)
				}}, nil
			},
		}, nil, nil)

		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_init_s",
			Name:          "volumes/vol_init_s",
			DatasetID:     "tank/vol_init_s",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
		}).Error)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_pub_s",
			Name:          "volumes/vol_pub_s",
			DatasetID:     "tank/vol_pub_s",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusPUBLISHED,
			ServerHost:    "hosts/hst_give",
		}).Error)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_staged_s",
			Name:          "volumes/vol_staged_s",
			DatasetID:     "tank/vol_staged_s",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusSTAGED,
			ServerHost:    "hosts/hst_give",
			ClientHost:    "hosts/hst_take",
			StagingPath:   "/mnt/stage",
		}).Error)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_mounted_s",
			Name:          "volumes/vol_mounted_s",
			DatasetID:     "tank/vol_mounted_s",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusMOUNTED,
			ServerHost:    "hosts/hst_give",
			ClientHost:    "hosts/hst_take",
			StagingPath:   "/mnt/stage",
			TargetPaths:   datatypes.JSONSlice[string]{"/mnt/pod"},
		}).Error)

		// UnstageVolume rejects INITIAL and PUBLISHED.
		for _, id := range []string{"vol_init_s", "vol_pub_s"} {
			_, err := svc.UnstageVolume(ctx, connect.NewRequest(&zfsilov1.UnstageVolumeRequest{Id: id}))
			require.Error(t, err)
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		}

		// DisconnectVolume rejects STAGED and MOUNTED without stale "volume staging" message.
		for _, id := range []string{"vol_staged_s", "vol_mounted_s"} {
			_, err := svc.DisconnectVolume(ctx, connect.NewRequest(&zfsilov1.DisconnectVolumeRequest{Id: id}))
			require.Error(t, err)
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
			assert.NotContains(t, err.Error(), "volume staging")
		}

		// StageVolume idempotency with trailing slash.
		_, err := svc.StageVolume(ctx, connect.NewRequest(&zfsilov1.StageVolumeRequest{
			Id:          "vol_staged_s",
			StagingPath: "/mnt/stage/",
		}))
		require.NoError(t, err)

		// MountVolume rejects canonicalized mount_path equal to staging_path.
		for _, mp := range []string{"/mnt/stage/", "/mnt/./stage"} {
			_, err := svc.MountVolume(ctx, connect.NewRequest(&zfsilov1.MountVolumeRequest{
				Id:        "vol_staged_s",
				MountPath: mp,
			}))
			require.Error(t, err)
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		}

		// MountVolume idempotency with trailing slash and UnmountVolume canonical match.
		_, err = svc.MountVolume(ctx, connect.NewRequest(&zfsilov1.MountVolumeRequest{
			Id:        "vol_mounted_s",
			MountPath: "/mnt/pod/",
		}))
		require.NoError(t, err)

		unmountResp, err := svc.UnmountVolume(ctx, connect.NewRequest(&zfsilov1.UnmountVolumeRequest{
			Id:        "vol_mounted_s",
			MountPath: "/mnt/pod/",
		}))
		require.NoError(t, err)
		assert.Equal(t, zfsilov1.Volume_STATUS_STAGED, unmountResp.Msg.Volume.Status)
		assert.Empty(t, unmountResp.Msg.Volume.TargetPaths)
	})

	t.Run("PublishVolume and ConnectVolume check order, roles, conflicts, higher-state idempotency, and nil safety", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		require.NoError(t, db.Create(&database.Host{
			ID:   "hst_nil_srv",
			Name: "hosts/hst_nil_srv",
			Role: datatypes.NewJSONType(database.HostRole{
				Type:   database.HostRoleTypeServer,
				Server: nil,
			}),
		}).Error)
		require.NoError(t, db.Create(&database.Host{
			ID:   "hst_empty_ep",
			Name: "hosts/hst_empty_ep",
			Role: datatypes.NewJSONType(database.HostRole{
				Type:   database.HostRoleTypeServer,
				Server: &database.HostRoleServer{Endpoint: "   "},
			}),
		}).Error)

		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, mockExecutorBuilder{}, nil, nil)

		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_check",
			Name:          "volumes/vol_check",
			DatasetID:     "tank/vol_check",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
			ServerHost:    "hosts/hst_give",
		}).Error)

		assertConnectMsgNoID := func(t *testing.T, err error) {
			t.Helper()
			var connectErr *connect.Error
			require.ErrorAs(t, err, &connectErr)
			assert.Equal(t, connect.CodeInvalidArgument, connectErr.Code())
			assert.NotContains(t, connectErr.Message(), "id")
		}

		// Empty server_host returns InvalidArgument free of "id".
		_, err := svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
			Id:         "vol_check",
			ServerHost: "",
		}))
		assertConnectMsgNoID(t, err)

		// Pinned mismatch returns InvalidArgument before host lookup and free of "id".
		_, err = svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
			Id:         "vol_check",
			ServerHost: "hosts/hst_unregistered",
		}))
		assertConnectMsgNoID(t, err)

		// Wrong role, nil Role.Server, and empty Endpoint all return InvalidArgument free of "id".
		for _, badHost := range []string{"hosts/hst_take", "hosts/hst_nil_srv", "hosts/hst_empty_ep"} {
			require.NoError(t, db.Model(&database.Volume{}).Where("id = ?", "vol_check").Update("server_host", badHost).Error)
			_, err = svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
				Id:         "vol_check",
				ServerHost: badHost,
			}))
			assertConnectMsgNoID(t, err)
		}

		// Higher-state idempotency and conflict checks for ISCSI and NVMEOF_TCP.
		for _, tr := range []struct {
			dbType  database.VolumeTransportType
			apiType zfsilov1.Volume_Transport
			other   zfsilov1.Volume_Transport
		}{
			{database.VolumeTransportTypeISCSI, zfsilov1.Volume_TRANSPORT_ISCSI, zfsilov1.Volume_TRANSPORT_NVMEOF_TCP},
			{database.VolumeTransportTypeNVMEOF_TCP, zfsilov1.Volume_TRANSPORT_NVMEOF_TCP, zfsilov1.Volume_TRANSPORT_ISCSI},
		} {
			for _, st := range []database.VolumeStatus{database.VolumeStatusCONNECTED, database.VolumeStatusSTAGED, database.VolumeStatusMOUNTED} {
				id := fmt.Sprintf("vol_hi_%s_%d", tr.dbType, st)
				require.NoError(t, db.Create(&database.Volume{
					ID:            id,
					Name:          "volumes/" + id,
					DatasetID:     "tank/" + id,
					CapacityBytes: 1024 * 1024,
					Status:        st,
					ServerHost:    "hosts/hst_give",
					ClientHost:    "hosts/hst_take",
					Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: tr.dbType}),
				}).Error)

				// Empty server_host and UNSPECIFIED transport succeed idempotently.
				_, err = svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{Id: id}))
				require.NoError(t, err)

				// Matching parameters succeed idempotently.
				_, err = svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
					Id:         id,
					ServerHost: "hosts/hst_give",
					Transport:  tr.apiType,
				}))
				require.NoError(t, err)

				// Conflicting server_host or transport returns InvalidArgument free of "id".
				_, err = svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
					Id:         id,
					ServerHost: "hosts/hst_other",
				}))
				assertConnectMsgNoID(t, err)

				_, err = svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
					Id:        id,
					Transport: tr.other,
				}))
				assertConnectMsgNoID(t, err)

				// ConnectVolume matching succeeds idempotently; conflict returns FailedPrecondition before host lookup.
				_, err = svc.ConnectVolume(ctx, connect.NewRequest(&zfsilov1.ConnectVolumeRequest{
					Id:         id,
					ClientHost: "hosts/hst_take",
				}))
				require.NoError(t, err)

				_, err = svc.ConnectVolume(ctx, connect.NewRequest(&zfsilov1.ConnectVolumeRequest{
					Id:         id,
					ClientHost: "hosts/hst_unregistered",
				}))
				require.Error(t, err)
				assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
			}
		}

		// ConnectVolume rejects non-CLIENT host role.
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_bad_role",
			Name:          "volumes/vol_bad_role",
			DatasetID:     "tank/vol_bad_role",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusPUBLISHED,
			ServerHost:    "hosts/hst_give",
			Transport: datatypes.NewJSONType(database.VolumeTransport{
				Type:  database.VolumeTransportTypeISCSI,
				ISCSI: &database.VolumeTransportISCSI{TargetAddress: "10.0.0.1", TargetIQN: "iqn.x"},
			}),
		}).Error)
		_, err = svc.ConnectVolume(ctx, connect.NewRequest(&zfsilov1.ConnectVolumeRequest{
			Id:         "vol_bad_role",
			ClientHost: "hosts/hst_give",
		}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

		// Nil nested transport pointer returns CodeInternal without panic.
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_nil_nested",
			Name:          "volumes/vol_nil_nested",
			DatasetID:     "tank/vol_nil_nested",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusPUBLISHED,
			ServerHost:    "hosts/hst_give",
			Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
		}).Error)
		_, err = svc.ConnectVolume(ctx, connect.NewRequest(&zfsilov1.ConnectVolumeRequest{
			Id:         "vol_nil_nested",
			ClientHost: "hosts/hst_take",
		}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	})

	t.Run("UpdateVolume on CONNECTED Volume with nil Role.Server returns InvalidArgument without panic", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		require.NoError(t, db.Create(&database.Host{
			ID:          "hst_nil_srv_upd",
			Name:        "hosts/hst_nil_srv_upd",
			Identifiers: datatypes.NewJSONSlice([]string{"iqn.2006-01.org.linux-iscsi.nilsrv"}),
			Role: datatypes.NewJSONType(database.HostRole{
				Type:   database.HostRoleTypeServer,
				Server: nil,
			}),
		}).Error)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_upd_nil_srv",
			Name:          "volumes/vol_upd_nil_srv",
			DatasetID:     "tank/vol_upd_nil_srv",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusCONNECTED,
			ServerHost:    "hosts/hst_nil_srv_upd",
			ClientHost:    "hosts/hst_take",
			Transport: datatypes.NewJSONType(database.VolumeTransport{
				Type:  database.VolumeTransportTypeISCSI,
				ISCSI: &database.VolumeTransportISCSI{TargetIQN: "iqn.2006-01.org.linux-iscsi.nilsrv:vol-upd-nil-srv"},
			}),
		}).Error)

		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, _ string) (*libcommand.CommandResult, error) {
					return exitResult(0)
				}}, nil
			},
		}
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
		payload, err := structpb.NewStruct(map[string]any{"id": "vol_upd_nil_srv", "capacity_bytes": float64(2 * 1024 * 1024)})
		require.NoError(t, err)
		_, err = svc.UpdateVolume(ctx, connect.NewRequest(&zfsilov1.UpdateVolumeRequest{Volume: payload}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("PublishVolume serializes host CLI mutations across Volumes sharing a SERVER Host", func(t *testing.T) {
		db := openFileServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		for _, id := range []string{"vol_share_a", "vol_share_b"} {
			require.NoError(t, db.Create(&database.Volume{
				ID:            id,
				Name:          "volumes/" + id,
				DatasetID:     "tank/" + id,
				CapacityBytes: 1024 * 1024,
				Status:        database.VolumeStatusINITIAL,
				ServerHost:    "hosts/hst_give",
			}).Error)
		}

		var inFlight atomic.Int32
		var maxInFlight atomic.Int32
		var cliCalls atomic.Int32
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "zfs list") {
						return exitResult(0)
					}
					if strings.Contains(cmd, "test -d") {
						return exitResult(1)
					}
					if strings.Contains(cmd, "targetcli") {
						cliCalls.Add(1)
						cur := inFlight.Add(1)
						for {
							prev := maxInFlight.Load()
							if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
								break
							}
						}
						time.Sleep(40 * time.Millisecond)
						inFlight.Add(-1)
					}
					return exitResult(0)
				}}, nil
			},
		}
		coord := service.NewHostCoordinator()
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, coord)

		errCh := make(chan error, 2)
		for _, id := range []string{"vol_share_a", "vol_share_b"} {
			go func(volID string) {
				_, err := svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
					Id:         volID,
					ServerHost: "hosts/hst_give",
					Transport:  zfsilov1.Volume_TRANSPORT_ISCSI,
				}))
				errCh <- err
			}(id)
		}
		require.NoError(t, <-errCh)
		require.NoError(t, <-errCh)
		assert.Greater(t, cliCalls.Load(), int32(0))
		assert.Equal(t, int32(1), maxInFlight.Load(), "shared host CLI mutations must serialize under LockHostOS")
	})

	t.Run("teardown happy path and check-before-mutate idempotency for Unmount, Unstage, Disconnect, and Unpublish", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			osExists bool
		}{
			{name: "happy path executes OS teardown", osExists: true},
			{name: "already-absent OS state skips mutations and clears SQLite", osExists: false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				db := openServiceTestDB(t)
				seedServerAndClientHosts(t, db)
				require.NoError(t, db.Create(&database.Volume{
					ID:            "vol_td",
					Name:          "volumes/vol_td",
					DatasetID:     "tank/vol_td",
					CapacityBytes: 1024 * 1024,
					Status:        database.VolumeStatusMOUNTED,
					ServerHost:    "hosts/hst_give",
					ClientHost:    "hosts/hst_take",
					StagingPath:   "/mnt/stage",
					TargetPaths:   datatypes.JSONSlice[string]{"/mnt/pod"},
					Transport: datatypes.NewJSONType(database.VolumeTransport{
						Type: database.VolumeTransportTypeISCSI,
						ISCSI: &database.VolumeTransportISCSI{
							TargetAddress:     "give",
							TargetIQN:         "iqn.2006-01.org.linux-iscsi.give:vol-td",
							TargetPassword:    "target-pw",
							InitiatorIQN:      "iqn.2006-01.org.linux-iscsi.take",
							InitiatorPassword: "init-pw",
						},
					}),
				}).Error)

				var cmds []string
				builder := mockExecutorBuilder{
					build: func(_ *database.Host) (libcommand.Executor, error) {
						return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
							cmds = append(cmds, cmd)
							switch {
							case strings.Contains(cmd, "mountpoint -q"):
								if tc.osExists {
									return exitResult(0)
								}
								return exitResult(1)
							case strings.Contains(cmd, "iscsiadm -m session"):
								if tc.osExists {
									return &libcommand.CommandResult{Stdout: "tcp: [1] give:3260,1 iqn.2006-01.org.linux-iscsi.give:vol-td\n"}, nil
								}
								return exitResult(21)
							case strings.Contains(cmd, "test -d"):
								if tc.osExists {
									return exitResult(0)
								}
								return exitResult(1)
							default:
								return exitResult(0)
							}
						}}, nil
					},
				}
				svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)

				// UnmountVolume
				cmds = nil
				unmountResp, err := svc.UnmountVolume(ctx, connect.NewRequest(&zfsilov1.UnmountVolumeRequest{
					Id:        "vol_td",
					MountPath: "/mnt/pod",
				}))
				require.NoError(t, err)
				assert.Equal(t, zfsilov1.Volume_STATUS_STAGED, unmountResp.Msg.Volume.Status)
				assert.Equal(t, tc.osExists, slicesContainsSubstr(cmds, "umount"))

				// UnstageVolume
				cmds = nil
				unstageResp, err := svc.UnstageVolume(ctx, connect.NewRequest(&zfsilov1.UnstageVolumeRequest{Id: "vol_td"}))
				require.NoError(t, err)
				assert.Equal(t, zfsilov1.Volume_STATUS_CONNECTED, unstageResp.Msg.Volume.Status)
				assert.Nil(t, unstageResp.Msg.Volume.StagingPath)
				assert.Equal(t, tc.osExists, slicesContainsSubstr(cmds, "umount"))

				// DisconnectVolume
				cmds = nil
				discResp, err := svc.DisconnectVolume(ctx, connect.NewRequest(&zfsilov1.DisconnectVolumeRequest{Id: "vol_td"}))
				require.NoError(t, err)
				assert.Equal(t, zfsilov1.Volume_STATUS_PUBLISHED, discResp.Msg.Volume.Status)
				assert.Nil(t, discResp.Msg.Volume.ClientHost)
				assert.Equal(t, tc.osExists, slicesContainsSubstr(cmds, "--logout"))
				assert.Equal(t, tc.osExists, slicesContainsSubstr(cmds, "targetcli"))

				// UnpublishVolume
				cmds = nil
				unpubResp, err := svc.UnpublishVolume(ctx, connect.NewRequest(&zfsilov1.UnpublishVolumeRequest{Id: "vol_td"}))
				require.NoError(t, err)
				assert.Equal(t, zfsilov1.Volume_STATUS_INITIAL, unpubResp.Msg.Volume.Status)
				assert.Equal(t, "hosts/hst_give", unpubResp.Msg.Volume.GetServerHost())
				assert.Nil(t, unpubResp.Msg.Volume.Transport)
				assert.Equal(t, tc.osExists, slicesContainsSubstr(cmds, "targetcli"))
			})
		}

		t.Run("DisconnectVolume CONNECTED transport error omits stale volume staging message", func(t *testing.T) {
			db := openServiceTestDB(t)
			seedServerAndClientHosts(t, db)
			require.NoError(t, db.Create(&database.Volume{
				ID:            "vol_disc_bad_tr",
				Name:          "volumes/vol_disc_bad_tr",
				DatasetID:     "tank/vol_disc_bad_tr",
				CapacityBytes: 1024 * 1024,
				Status:        database.VolumeStatusCONNECTED,
				ServerHost:    "hosts/hst_give",
				ClientHost:    "hosts/hst_take",
				Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeUNSPECIFIED}),
			}).Error)

			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, _ string) (*libcommand.CommandResult, error) {
						return exitResult(0)
					}}, nil
				},
			}
			svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
			_, err := svc.DisconnectVolume(ctx, connect.NewRequest(&zfsilov1.DisconnectVolumeRequest{Id: "vol_disc_bad_tr"}))
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "volume staging")
		})
	})

	t.Run("ConnectVolume runs detached Unauthorize when ConnectTarget fails after Authorize", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_unauth_rb",
			Name:          "volumes/vol_unauth_rb",
			DatasetID:     "tank/vol_unauth_rb",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusPUBLISHED,
			ServerHost:    "hosts/hst_give",
			Transport: datatypes.NewJSONType(database.VolumeTransport{
				Type: database.VolumeTransportTypeISCSI,
				ISCSI: &database.VolumeTransportISCSI{
					TargetAddress:  "give",
					TargetIQN:      "iqn.2006-01.org.linux-iscsi.give:vol-unauth-rb",
					TargetPassword: "target-pw",
				},
			}),
		}).Error)

		callCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		var unauthorized atomic.Bool
		var unauthCtxAlive atomic.Bool
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(execCtx context.Context, cmd string) (*libcommand.CommandResult, error) {
					switch {
					case strings.Contains(cmd, "test -d"):
						return exitResult(1)
					case strings.Contains(cmd, "iscsiadm -m session"):
						return exitResult(21)
					case strings.Contains(cmd, "targetcli") && strings.Contains(cmd, "delete "):
						unauthorized.Store(true)
						unauthCtxAlive.Store(execCtx.Err() == nil)
						return exitResult(0)
					case strings.Contains(cmd, "iscsiadm") && strings.Contains(cmd, "--login"):
						cancel()
						return nil, errors.New("login failed")
					default:
						return exitResult(0)
					}
				}}, nil
			},
		}
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
		_, err := svc.ConnectVolume(callCtx, connect.NewRequest(&zfsilov1.ConnectVolumeRequest{
			Id:         "vol_unauth_rb",
			ClientHost: "hosts/hst_take",
		}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeInternal, connect.CodeOf(err))
		assert.True(t, unauthorized.Load(), "expected Unauthorize rollback after ConnectTarget failure")
		assert.True(t, unauthCtxAlive.Load(), "expected detached live context for Unauthorize rollback")
	})

	t.Run("DeleteVolume unpublishes lingering deterministic IQN and NQN targets before zfs destroy", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_del_orphan",
			Name:          "volumes/vol_del_orphan",
			DatasetID:     "tank/vol_del_orphan",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
			ServerHost:    "hosts/hst_give",
		}).Error)

		var steps []string
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					switch {
					case strings.Contains(cmd, "test -d"):
						return exitResult(0)
					case strings.Contains(cmd, "targetcli"):
						steps = append(steps, "unpublish-iscsi")
					case strings.Contains(cmd, "nvmet") || strings.Contains(cmd, "rmdir"):
						if !slicesContainsSubstr(steps, "unpublish-nvme") {
							steps = append(steps, "unpublish-nvme")
						}
					case strings.Contains(cmd, "zfs destroy"):
						steps = append(steps, "zfs-destroy")
					}
					return exitResult(0)
				}}, nil
			},
		}
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)
		_, err := svc.DeleteVolume(ctx, connect.NewRequest(&zfsilov1.DeleteVolumeRequest{Id: "vol_del_orphan"}))
		require.NoError(t, err)
		assert.Equal(t, "zfs-destroy", steps[len(steps)-1])
		assert.True(t, slicesContainsSubstr(steps, "unpublish-iscsi"))
		assert.True(t, slicesContainsSubstr(steps, "unpublish-nvme"))

		var count int64
		require.NoError(t, db.Model(&database.Volume{}).Where("id = ?", "vol_del_orphan").Count(&count).Error)
		assert.Equal(t, int64(0), count)
	})

	t.Run("PublishVolume Tx 2 aborts on concurrent serverHost update, and teardown uses persisted Transport IDs", func(t *testing.T) {
		t.Run("PublishVolume aborts when serverHost changes during OS phase", func(t *testing.T) {
			db := openFileServiceTestDB(t)
			seedServerAndClientHosts(t, db)
			coord := service.NewHostCoordinator()
			hostSvc := service.NewHostService(db, &converterimpl.HostConverterImpl{}, coord)
			require.NoError(t, db.Create(&database.Volume{
				ID:            "vol_srv_swap",
				Name:          "volumes/vol_srv_swap",
				DatasetID:     "tank/vol_srv_swap",
				CapacityBytes: 1024 * 1024,
				Status:        database.VolumeStatusINITIAL,
				ServerHost:    "hosts/hst_give",
			}).Error)

			var rotatedOnce sync.Once
			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						if strings.Contains(cmd, "zfs list") {
							return exitResult(0)
						}
						if strings.Contains(cmd, "test -d") {
							rotatedOnce.Do(func() {
								payload, err := structpb.NewStruct(map[string]any{"id": "hst_give", "key": "rotated-server-key"})
								require.NoError(t, err)
								_, err = hostSvc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: payload}))
								require.NoError(t, err)
							})
							return exitResult(1)
						}
						return exitResult(0)
					}}, nil
				},
			}
			svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, coord)
			_, err := svc.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
				Id:         "vol_srv_swap",
				ServerHost: "hosts/hst_give",
				Transport:  zfsilov1.Volume_TRANSPORT_ISCSI,
			}))
			require.Error(t, err)
			assert.Equal(t, connect.CodeAborted, connect.CodeOf(err))
		})

		t.Run("UnpublishVolume and DisconnectVolume use persisted Transport IDs after Host.Identifiers changes", func(t *testing.T) {
			db := openServiceTestDB(t)
			seedServerAndClientHosts(t, db)
			hostSvc := service.NewHostService(db, &converterimpl.HostConverterImpl{}, nil)
			require.NoError(t, db.Create(&database.Volume{
				ID:            "vol_persisted_ids",
				Name:          "volumes/vol_persisted_ids",
				DatasetID:     "tank/vol_persisted_ids",
				CapacityBytes: 1024 * 1024,
				Status:        database.VolumeStatusCONNECTED,
				ServerHost:    "hosts/hst_give",
				ClientHost:    "hosts/hst_take",
				Transport: datatypes.NewJSONType(database.VolumeTransport{
					Type: database.VolumeTransportTypeISCSI,
					ISCSI: &database.VolumeTransportISCSI{
						TargetAddress:     "give",
						TargetIQN:         "iqn.2006-01.org.linux-iscsi.old-give:vol-persisted-ids",
						TargetPassword:    "target-pw",
						InitiatorIQN:      "iqn.2006-01.org.linux-iscsi.old-take",
						InitiatorPassword: "init-pw",
					},
				}),
			}).Error)

			for _, upd := range []map[string]any{
				{"id": "hst_give", "identifiers": []any{"iqn.2006-01.org.linux-iscsi.new-give"}},
				{"id": "hst_take", "identifiers": []any{"iqn.2006-01.org.linux-iscsi.new-take"}},
			} {
				payload, err := structpb.NewStruct(upd)
				require.NoError(t, err)
				_, err = hostSvc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: payload}))
				require.NoError(t, err)
			}

			var cmds []string
			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						cmds = append(cmds, cmd)
						if strings.Contains(cmd, "iscsiadm -m session") {
							return &libcommand.CommandResult{Stdout: "tcp: [1] give:3260,1 iqn.2006-01.org.linux-iscsi.old-give:vol-persisted-ids\n"}, nil
						}
						return exitResult(0)
					}}, nil
				},
			}
			svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)

			_, err := svc.DisconnectVolume(ctx, connect.NewRequest(&zfsilov1.DisconnectVolumeRequest{Id: "vol_persisted_ids"}))
			require.NoError(t, err)
			assert.True(t, slicesContainsSubstr(cmds, "iqn.2006-01.org.linux-iscsi.old-take"))
			assert.False(t, slicesContainsSubstr(cmds, "iqn.2006-01.org.linux-iscsi.new-take"))

			cmds = nil
			_, err = svc.UnpublishVolume(ctx, connect.NewRequest(&zfsilov1.UnpublishVolumeRequest{Id: "vol_persisted_ids"}))
			require.NoError(t, err)
			assert.True(t, slicesContainsSubstr(cmds, "iqn.2006-01.org.linux-iscsi.old-give:vol-persisted-ids"))
			assert.False(t, slicesContainsSubstr(cmds, "iqn.2006-01.org.linux-iscsi.new-give"))
		})
	})

	t.Run("root path rejection and idempotent MountVolume chmod 0777 retry", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_root_chmod",
			Name:          "volumes/vol_root_chmod",
			DatasetID:     "tank/vol_root_chmod",
			CapacityBytes: 1024 * 1024,
			Mode:          database.VolumeModeFILESYSTEM,
			Status:        database.VolumeStatusSTAGED,
			ServerHost:    "hosts/hst_give",
			ClientHost:    "hosts/hst_take",
			StagingPath:   "/mnt/stage",
		}).Error)

		var cmds []string
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					cmds = append(cmds, cmd)
					return exitResult(0)
				}}, nil
			},
		}
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, nil, nil)

		for _, bad := range []string{"/", "///", "/mnt/.."} {
			_, err := svc.StageVolume(ctx, connect.NewRequest(&zfsilov1.StageVolumeRequest{Id: "vol_root_chmod", StagingPath: bad}))
			require.Error(t, err)
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

			_, err = svc.MountVolume(ctx, connect.NewRequest(&zfsilov1.MountVolumeRequest{Id: "vol_root_chmod", MountPath: bad}))
			require.Error(t, err)
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

			_, err = svc.UnmountVolume(ctx, connect.NewRequest(&zfsilov1.UnmountVolumeRequest{Id: "vol_root_chmod", MountPath: bad}))
			require.Error(t, err)
			assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		}
		assert.Empty(t, cmds)

		_, err := svc.MountVolume(ctx, connect.NewRequest(&zfsilov1.MountVolumeRequest{
			Id:        "vol_root_chmod",
			MountPath: "/mnt/pod",
		}))
		require.NoError(t, err)
		assert.Equal(t, []string{"mountpoint -q '/mnt/pod'", "chmod 0777 /mnt/pod"}, cmds)
	})
}

func slicesContainsSubstr(items []string, sub string) bool {
	for _, item := range items {
		if strings.Contains(item, sub) {
			return true
		}
	}
	return false
}
