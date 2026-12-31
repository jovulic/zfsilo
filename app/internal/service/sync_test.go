package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	zfsilov1 "github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1"
	converterimpl "github.com/jovulic/zfsilo/app/internal/converter/impl"
	"github.com/jovulic/zfsilo/app/internal/database"
	"github.com/jovulic/zfsilo/app/internal/service"
	libcommand "github.com/jovulic/zfsilo/lib/command"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
)

func TestVolumeSyncerEndpointsAndProbes(t *testing.T) {
	ctx := context.Background()

	t.Run("reconciles LOCAL and distinct-endpoint REMOTE SERVER Hosts for ISCSI and NVMEOF_TCP", func(t *testing.T) {
		for _, hostCase := range []struct {
			name string
			conn database.HostConnection
		}{
			{
				name: "LOCAL with nil Remote",
				conn: database.HostConnection{
					Type:  database.HostConnectionTypeLocal,
					Local: &database.HostConnectionLocal{},
				},
			},
			{
				name: "REMOTE with distinct data-plane endpoint",
				conn: database.HostConnection{
					Type: database.HostConnectionTypeRemote,
					Remote: &database.HostConnectionRemote{
						Address:  "192.168.100.10",
						Port:     22,
						Username: "root",
					},
				},
			},
		} {
			for _, tr := range []database.VolumeTransportType{
				database.VolumeTransportTypeISCSI,
				database.VolumeTransportTypeNVMEOF_TCP,
			} {
				for _, status := range []database.VolumeStatus{
					database.VolumeStatusCONNECTED,
					database.VolumeStatusSTAGED,
				} {
					t.Run(fmt.Sprintf("%s/%s/%s", hostCase.name, tr, status), func(t *testing.T) {
						db := openServiceTestDB(t)
						require.NoError(t, db.Create(&database.Host{
							ID:          "hst_give",
							Name:        "hosts/hst_give",
							Identifiers: datatypes.NewJSONSlice([]string{"iqn.2006-01.org.linux-iscsi.give", "nqn.2014-08.org.nvmexpress:give"}),
							Key:         "server-key",
							Role: datatypes.NewJSONType(database.HostRole{
								Type:   database.HostRoleTypeServer,
								Server: &database.HostRoleServer{Endpoint: "10.99.0.1"},
							}),
							Connection: datatypes.NewJSONType(hostCase.conn),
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

						vol := &database.Volume{
							ID:            "vol_ep",
							Name:          "volumes/vol_ep",
							DatasetID:     "tank/vol_ep",
							CapacityBytes: 1024 * 1024,
							Mode:          database.VolumeModeBLOCK,
							Status:        status,
							ServerHost:    "hosts/hst_give",
							ClientHost:    "hosts/hst_take",
							StagingPath:   "/mnt/stage",
							Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: tr}),
						}

						var mu sync.Mutex
						var cmds []string
						var builtForServer atomic.Int32
						builder := mockExecutorBuilder{
							build: func(h *database.Host) (libcommand.Executor, error) {
								if h.Name == "hosts/hst_give" {
									builtForServer.Add(1)
								}
								return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
									mu.Lock()
									cmds = append(cmds, cmd)
									mu.Unlock()
									switch {
									case strings.Contains(cmd, "zfs list"):
										return exitResult(0)
									case strings.Contains(cmd, "test -d"):
										if strings.Contains(cmd, "acls/") || strings.Contains(cmd, "allowed_hosts/") {
											return exitResult(1)
										}
										return exitResult(0)
									case strings.Contains(cmd, "iscsiadm -m session"):
										return exitResult(21)
									case strings.Contains(cmd, "nvme list-subsys"):
										return &libcommand.CommandResult{Stdout: ""}, nil
									case strings.Contains(cmd, "mountpoint -q"):
										return exitResult(1)
									case strings.Contains(cmd, "ls -1"):
										return &libcommand.CommandResult{Stdout: "/dev/sda\n"}, nil
									default:
										return exitResult(0)
									}
								}}, nil
							},
						}

						syncer := service.NewVolumeSyncer(db, builder, nil)
						require.NoError(t, syncer.Sync(ctx, vol))

						mu.Lock()
						joined := strings.Join(cmds, "\n")
						mu.Unlock()
						assert.Contains(t, joined, "10.99.0.1")
						assert.NotContains(t, joined, "192.168.100.10")

						if status == database.VolumeStatusSTAGED {
							// Only syncZFS, syncPublish, and syncConnect build an executor for ServerHost; syncStage does not.
							assert.Equal(t, int32(3), builtForServer.Load())
						}
					})
				}
			}
		}
	})

	t.Run("exact token matching avoids vol_1 vs vol_10 prefix false positives", func(t *testing.T) {
		t.Run("ISCSI unpiped iscsiadm -m session", func(t *testing.T) {
			db := openServiceTestDB(t)
			seedServerAndClientHosts(t, db)
			vol := &database.Volume{
				ID:            "vol_1",
				Name:          "volumes/vol_1",
				DatasetID:     "tank/vol_1",
				CapacityBytes: 1024 * 1024,
				Status:        database.VolumeStatusCONNECTED,
				ServerHost:    "hosts/hst_give",
				ClientHost:    "hosts/hst_take",
				Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
			}

			var cmds []string
			var loginCalled bool
			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						cmds = append(cmds, cmd)
						if strings.Contains(cmd, "test -d") {
							return exitResult(0)
						}
						if strings.Contains(cmd, "iscsiadm -m session") {
							assert.NotContains(t, cmd, "|")
							return &libcommand.CommandResult{Stdout: "tcp: [1] 10.0.0.1:3260,1 iqn.2006-01.org.linux-iscsi.give:vol-10\n"}, nil
						}
						if strings.Contains(cmd, "--login") {
							loginCalled = true
						}
						return exitResult(0)
					}}, nil
				},
			}

			syncer := service.NewVolumeSyncer(db, builder, nil)
			require.NoError(t, syncer.Sync(ctx, vol))
			assert.True(t, loginCalled)
		})

		t.Run("NVMEOF_TCP nvme list-subsys without -n", func(t *testing.T) {
			db := openServiceTestDB(t)
			seedServerAndClientHosts(t, db)
			vol := &database.Volume{
				ID:            "vol_1",
				Name:          "volumes/vol_1",
				DatasetID:     "tank/vol_1",
				CapacityBytes: 1024 * 1024,
				Status:        database.VolumeStatusCONNECTED,
				ServerHost:    "hosts/hst_give",
				ClientHost:    "hosts/hst_take",
				Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeNVMEOF_TCP}),
			}

			var connectCalled bool
			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						if strings.Contains(cmd, "test -d") {
							return exitResult(0)
						}
						if strings.Contains(cmd, "nvme list-subsys") {
							assert.NotContains(t, cmd, "-n")
							return &libcommand.CommandResult{Stdout: "nvme-subsys0 - NQN=nqn.2014-08.org.nvmexpress:give:vol-10\n"}, nil
						}
						if strings.Contains(cmd, "nvme connect") {
							connectCalled = true
						}
						return exitResult(0)
					}}, nil
				},
			}

			syncer := service.NewVolumeSyncer(db, builder, nil)
			require.NoError(t, syncer.Sync(ctx, vol))
			assert.True(t, connectCalled)
		})
	})

	t.Run("syncMount unmount-only without StagingPath and empty TargetPaths skips executor", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)

		var buildCount int
		var cmds []string
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				buildCount++
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					cmds = append(cmds, cmd)
					if strings.Contains(cmd, "mountpoint -q") {
						return exitResult(0)
					}
					return exitResult(0)
				}}, nil
			},
		}
		syncer := service.NewVolumeSyncer(db, builder, nil)

		// Empty TargetPaths skips BuildExecutor completely.
		require.NoError(t, syncer.Sync(ctx, &database.Volume{
			ID:          "vol_empty_tp",
			Status:      database.VolumeStatusINITIAL,
			ClientHost:  "hosts/hst_take",
			StagingPath: "",
		}))
		assert.Equal(t, 0, buildCount)

		// !IsMounted() with empty StagingPath unmounts without mkdir/install/mount.
		require.NoError(t, syncer.Sync(ctx, &database.Volume{
			ID:          "vol_unmount_only",
			Status:      database.VolumeStatusINITIAL,
			ClientHost:  "hosts/hst_take",
			StagingPath: "",
			TargetPaths: datatypes.JSONSlice[string]{"/mnt/pod/"},
		}))
		assert.Equal(t, 1, buildCount)
		assert.Equal(t, []string{
			"mountpoint -q '/mnt/pod'",
			"umount '/mnt/pod'",
		}, cmds)
	})

	t.Run("syncStage uses WaitForDevice, skips server executor, and skips publishHost query when already mounted", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)

		var serverBuilds int
		var lsPolls int
		builder := mockExecutorBuilder{
			build: func(h *database.Host) (libcommand.Executor, error) {
				if h.Name == "hosts/hst_give" {
					serverBuilds++
				}
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					switch {
					case strings.Contains(cmd, "zfs list"), strings.Contains(cmd, "test -d"):
						return exitResult(0)
					case strings.Contains(cmd, "iscsiadm -m session"):
						return &libcommand.CommandResult{Stdout: "tcp: [1] 10.0.0.1:3260,1 iqn.2006-01.org.linux-iscsi.give:vol-stage-wait\n"}, nil
					case strings.Contains(cmd, "mountpoint -q"):
						return exitResult(1)
					case strings.Contains(cmd, "ls -1"):
						lsPolls++
						if lsPolls == 1 {
							return &libcommand.CommandResult{Stdout: ""}, nil
						}
						return &libcommand.CommandResult{Stdout: "/dev/disk/by-path/ip-10.0.0.1-iscsi-vol-1-lun-0\n"}, nil
					default:
						return exitResult(0)
					}
				}}, nil
			},
		}
		syncer := service.NewVolumeSyncer(db, builder, nil)

		vol := &database.Volume{
			ID:          "vol_stage_wait",
			Mode:        database.VolumeModeBLOCK,
			Status:      database.VolumeStatusSTAGED,
			ServerHost:  "hosts/hst_give",
			ClientHost:  "hosts/hst_take",
			StagingPath: "/mnt/stage",
			Transport:   datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
		}
		require.NoError(t, syncer.Sync(ctx, vol))
		// Only syncZFS, syncPublish, and syncConnect build an executor for ServerHost; syncStage does not.
		assert.Equal(t, 3, serverBuilds)
		assert.Equal(t, 2, lsPolls)

		// Delete hst_give after syncConnect finishes: when already mounted, syncStage must not query publishHost.
		mountedDB := openServiceTestDB(t)
		seedServerAndClientHosts(t, mountedDB)
		mountedBuilder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					switch {
					case strings.Contains(cmd, "zfs list"), strings.Contains(cmd, "test -d"), strings.Contains(cmd, "mountpoint -q"):
						return exitResult(0)
					case strings.Contains(cmd, "iscsiadm -m session"):
						require.NoError(t, mountedDB.Where("id = ?", "hst_give").Delete(&database.Host{}).Error)
						return &libcommand.CommandResult{Stdout: "tcp: [1] 10.0.0.1:3260,1 iqn.2006-01.org.linux-iscsi.give:vol-stage-wait\n"}, nil
					default:
						return exitResult(0)
					}
				}}, nil
			},
		}
		require.NoError(t, service.NewVolumeSyncer(mountedDB, mountedBuilder, nil).Sync(ctx, vol))

		// When not mounted, syncStage lazily queries publishHost and fails if it was deleted.
		unmountedDB := openServiceTestDB(t)
		seedServerAndClientHosts(t, unmountedDB)
		unmountedBuilder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					switch {
					case strings.Contains(cmd, "zfs list"), strings.Contains(cmd, "test -d"):
						return exitResult(0)
					case strings.Contains(cmd, "iscsiadm -m session"):
						require.NoError(t, unmountedDB.Where("id = ?", "hst_give").Delete(&database.Host{}).Error)
						return &libcommand.CommandResult{Stdout: "tcp: [1] 10.0.0.1:3260,1 iqn.2006-01.org.linux-iscsi.give:vol-stage-wait\n"}, nil
					case strings.Contains(cmd, "mountpoint -q"):
						return exitResult(1)
					default:
						return exitResult(0)
					}
				}}, nil
			},
		}
		err := service.NewVolumeSyncer(unmountedDB, unmountedBuilder, nil).Sync(ctx, vol)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "hosts/hst_give")
	})

	t.Run("syncConnect errors when IsConnected lacks ServerHost or ClientHost and no-ops otherwise", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		var buildCount int
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				buildCount++
				return funcExecutor{fn: func(_ context.Context, _ string) (*libcommand.CommandResult, error) {
					return exitResult(0)
				}}, nil
			},
		}
		syncer := service.NewVolumeSyncer(db, builder, nil)

		require.NoError(t, syncer.Sync(ctx, &database.Volume{
			ID:         "vol_init_empty_server",
			Status:     database.VolumeStatusINITIAL,
			ClientHost: "hosts/hst_take",
		}))
		assert.Equal(t, 0, buildCount)

		err := syncer.Sync(ctx, &database.Volume{
			ID:         "vol_conn_no_client",
			Status:     database.VolumeStatusCONNECTED,
			ServerHost: "hosts/hst_give",
			Transport:  datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "missing server_host or client_host")

		err = syncer.Sync(ctx, &database.Volume{
			ID:         "vol_conn_no_server",
			Status:     database.VolumeStatusCONNECTED,
			ClientHost: "hosts/hst_take",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "missing server_host or client_host")
	})

	t.Run("syncPublish cleans orphaned deterministic IQN and NQN targets on pinned INITIAL Volumes", func(t *testing.T) {
		for _, tr := range []database.VolumeTransportType{
			database.VolumeTransportTypeUNSPECIFIED,
			database.VolumeTransportTypeISCSI,
			database.VolumeTransportTypeNVMEOF_TCP,
		} {
			t.Run(string(tr), func(t *testing.T) {
				db := openServiceTestDB(t)
				seedServerAndClientHosts(t, db)
				var cmds []string
				var builds int
				builder := mockExecutorBuilder{
					build: func(_ *database.Host) (libcommand.Executor, error) {
						builds++
						return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
							cmds = append(cmds, cmd)
							if strings.Contains(cmd, "test -d") || strings.Contains(cmd, "zfs list") {
								return exitResult(0)
							}
							return exitResult(0)
						}}, nil
					},
				}
				syncer := service.NewVolumeSyncer(db, builder, nil)

				// Unpinned Volume returns nil without building an executor.
				require.NoError(t, syncer.Sync(ctx, &database.Volume{
					ID:        "vol_unpinned",
					Status:    database.VolumeStatusINITIAL,
					Transport: datatypes.NewJSONType(database.VolumeTransport{Type: tr}),
				}))
				assert.Equal(t, 0, builds)

				// Pinned INITIAL Volume probes and unpublishes both IQN and NQN targets.
				require.NoError(t, syncer.Sync(ctx, &database.Volume{
					ID:         "vol_orphan",
					Status:     database.VolumeStatusINITIAL,
					ServerHost: "hosts/hst_give",
					Transport:  datatypes.NewJSONType(database.VolumeTransport{Type: tr}),
				}))
				assert.Equal(t, 2, builds)
				joined := strings.Join(cmds, "\n")
				assert.Contains(t, joined, "targetcli")
				assert.Contains(t, joined, "nvmetcli")
			})
		}
	})

	t.Run("Sync runs top-down teardown first and bottom-up bring-up second", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)

		t.Run("INITIAL tears down Mount -> Stage -> Connect -> Publish before zfs", func(t *testing.T) {
			var steps []string
			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						switch {
						case strings.Contains(cmd, "mountpoint -q"):
							return exitResult(0)
						case strings.Contains(cmd, "umount '/mnt/pod'"):
							steps = append(steps, "unmount")
						case strings.Contains(cmd, "umount '/mnt/stage'"):
							steps = append(steps, "unstage")
						case strings.Contains(cmd, "iscsiadm -m session"):
							return &libcommand.CommandResult{Stdout: "tcp: [1] 10.0.0.1:3260,1 iqn.2006-01.org.linux-iscsi.give:vol-ord\n"}, nil
						case strings.Contains(cmd, "--logout"):
							steps = append(steps, "disconnect")
						case strings.Contains(cmd, "test -d"):
							return exitResult(0)
						case strings.Contains(cmd, "delete iqn.2006-01.org.linux-iscsi.take"):
							steps = append(steps, "unauthorize")
						case strings.Contains(cmd, "delete iqn.2006-01.org.linux-iscsi.give:vol-ord"):
							steps = append(steps, "unpublish-iscsi")
						case strings.Contains(cmd, "nvmetcli"):
							steps = append(steps, "unpublish-nvme")
						case strings.Contains(cmd, "zfs list"):
							steps = append(steps, "zfs")
							return exitResult(0)
						}
						return exitResult(0)
					}}, nil
				},
			}
			syncer := service.NewVolumeSyncer(db, builder, nil)
			err := syncer.Sync(ctx, &database.Volume{
				ID:          "vol_ord",
				DatasetID:   "tank/vol_ord",
				Status:      database.VolumeStatusINITIAL,
				ServerHost:  "hosts/hst_give",
				ClientHost:  "hosts/hst_take",
				StagingPath: "/mnt/stage",
				TargetPaths: datatypes.JSONSlice[string]{"/mnt/pod"},
				Transport:   datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
			})
			require.NoError(t, err)
			assert.Equal(t, []string{"unmount", "unstage", "disconnect", "unauthorize", "unpublish-iscsi", "unpublish-nvme", "zfs"}, steps)
		})

		t.Run("PUBLISHED tears down before publishing", func(t *testing.T) {
			var steps []string
			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						switch {
						case strings.Contains(cmd, "mountpoint -q"):
							return exitResult(0)
						case strings.Contains(cmd, "umount '/mnt/pod'"):
							steps = append(steps, "unmount")
						case strings.Contains(cmd, "umount '/mnt/stage'"):
							steps = append(steps, "unstage")
						case strings.Contains(cmd, "iscsiadm -m session"):
							return &libcommand.CommandResult{Stdout: "tcp: [1] 10.0.0.1:3260,1 iqn.2006-01.org.linux-iscsi.give:vol-ord-pub\n"}, nil
						case strings.Contains(cmd, "--logout"):
							steps = append(steps, "disconnect")
						case strings.Contains(cmd, "acls/") && strings.Contains(cmd, "test -d"):
							return exitResult(0)
						case strings.Contains(cmd, "delete iqn.2006-01.org.linux-iscsi.take"):
							steps = append(steps, "unauthorize")
						case strings.Contains(cmd, "test -d"):
							return exitResult(1)
						case strings.Contains(cmd, "zfs list"):
							steps = append(steps, "zfs")
							return exitResult(0)
						case strings.Contains(cmd, "create iqn.2006-01.org.linux-iscsi.give:vol-ord-pub"):
							steps = append(steps, "publish")
						}
						return exitResult(0)
					}}, nil
				},
			}
			syncer := service.NewVolumeSyncer(db, builder, nil)
			err := syncer.Sync(ctx, &database.Volume{
				ID:          "vol_ord_pub",
				DatasetID:   "tank/vol_ord_pub",
				Status:      database.VolumeStatusPUBLISHED,
				ServerHost:  "hosts/hst_give",
				ClientHost:  "hosts/hst_take",
				StagingPath: "/mnt/stage",
				TargetPaths: datatypes.JSONSlice[string]{"/mnt/pod"},
				Transport:   datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
			})
			require.NoError(t, err)
			assert.Equal(t, []string{"unmount", "unstage", "disconnect", "unauthorize", "zfs", "publish"}, steps)
		})

		t.Run("CONNECTED tears down Mount -> Stage before bringing up ZFS -> Publish -> Connect", func(t *testing.T) {
			var steps []string
			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						switch {
						case strings.Contains(cmd, "mountpoint -q"):
							return exitResult(0)
						case strings.Contains(cmd, "umount '/mnt/pod'"):
							steps = append(steps, "unmount")
						case strings.Contains(cmd, "umount '/mnt/stage'"):
							steps = append(steps, "unstage")
						case strings.Contains(cmd, "zfs list"):
							steps = append(steps, "zfs")
							return exitResult(0)
						case strings.Contains(cmd, "test -d"):
							return exitResult(1)
						case strings.Contains(cmd, "create iqn.2006-01.org.linux-iscsi.give:vol-ord-conn"):
							steps = append(steps, "publish")
						case strings.Contains(cmd, "create iqn.2006-01.org.linux-iscsi.take"):
							steps = append(steps, "authorize")
						case strings.Contains(cmd, "iscsiadm -m session"):
							return exitResult(21)
						case strings.Contains(cmd, "--login"):
							steps = append(steps, "connect")
						}
						return exitResult(0)
					}}, nil
				},
			}
			syncer := service.NewVolumeSyncer(db, builder, nil)
			err := syncer.Sync(ctx, &database.Volume{
				ID:          "vol_ord_conn",
				DatasetID:   "tank/vol_ord_conn",
				Status:      database.VolumeStatusCONNECTED,
				ServerHost:  "hosts/hst_give",
				ClientHost:  "hosts/hst_take",
				StagingPath: "/mnt/stage",
				TargetPaths: datatypes.JSONSlice[string]{"/mnt/pod"},
				Transport:   datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
			})
			require.NoError(t, err)
			assert.Equal(t, []string{"unmount", "unstage", "zfs", "publish", "authorize", "connect"}, steps)
		})

		t.Run("STAGED tears down Mount before bringing up ZFS -> Publish -> Connect -> Stage", func(t *testing.T) {
			var steps []string
			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						switch {
						case strings.Contains(cmd, "mountpoint -q '/mnt/pod'"):
							return exitResult(0)
						case strings.Contains(cmd, "umount '/mnt/pod'"):
							steps = append(steps, "unmount")
						case strings.Contains(cmd, "zfs list"):
							steps = append(steps, "zfs")
							return exitResult(0)
						case strings.Contains(cmd, "test -d"):
							return exitResult(0)
						case strings.Contains(cmd, "iscsiadm -m session"):
							return &libcommand.CommandResult{Stdout: "tcp: [1] 10.0.0.1:3260,1 iqn.2006-01.org.linux-iscsi.give:vol-ord-stg\n"}, nil
						case strings.Contains(cmd, "mountpoint -q '/mnt/stage'"):
							return exitResult(1)
						case strings.Contains(cmd, "ls -1"):
							return &libcommand.CommandResult{Stdout: "/dev/sda\n"}, nil
						case strings.Contains(cmd, "mount -o 'bind' '/dev/sda' '/mnt/stage'"):
							steps = append(steps, "stage")
						}
						return exitResult(0)
					}}, nil
				},
			}
			syncer := service.NewVolumeSyncer(db, builder, nil)
			err := syncer.Sync(ctx, &database.Volume{
				ID:          "vol_ord_stg",
				DatasetID:   "tank/vol_ord_stg",
				Mode:        database.VolumeModeBLOCK,
				Status:      database.VolumeStatusSTAGED,
				ServerHost:  "hosts/hst_give",
				ClientHost:  "hosts/hst_take",
				StagingPath: "/mnt/stage",
				TargetPaths: datatypes.JSONSlice[string]{"/mnt/pod"},
				Transport:   datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
			})
			require.NoError(t, err)
			assert.Equal(t, []string{"unmount", "zfs", "stage"}, steps)
		})

		t.Run("MOUNTED brings up ZFS -> Publish -> Connect -> Stage -> Mount", func(t *testing.T) {
			var steps []string
			builder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						switch {
						case strings.Contains(cmd, "zfs list"):
							steps = append(steps, "zfs")
							return zfsNotFoundResult()
						case strings.Contains(cmd, "zfs create"):
							steps = append(steps, "zfs-create")
						case strings.Contains(cmd, "test -d"):
							return exitResult(1)
						case strings.Contains(cmd, "create iqn.2006-01.org.linux-iscsi.give:vol-ord-mnt"):
							steps = append(steps, "publish")
						case strings.Contains(cmd, "create iqn.2006-01.org.linux-iscsi.take"):
							steps = append(steps, "authorize")
						case strings.Contains(cmd, "iscsiadm -m session"):
							return exitResult(21)
						case strings.Contains(cmd, "--login"):
							steps = append(steps, "connect")
						case strings.Contains(cmd, "mountpoint -q"):
							return exitResult(1)
						case strings.Contains(cmd, "ls -1"):
							return &libcommand.CommandResult{Stdout: "/dev/sda\n"}, nil
						case strings.Contains(cmd, "mount -o 'bind' '/dev/sda' '/mnt/stage'"):
							steps = append(steps, "stage")
						case strings.Contains(cmd, "mount -o 'bind' '/mnt/stage' '/mnt/pod'"):
							steps = append(steps, "mount")
						}
						return exitResult(0)
					}}, nil
				},
			}
			syncer := service.NewVolumeSyncer(db, builder, nil)
			err := syncer.Sync(ctx, &database.Volume{
				ID:            "vol_ord_mnt",
				DatasetID:     "tank/vol_ord_mnt",
				CapacityBytes: 1024 * 1024,
				Mode:          database.VolumeModeBLOCK,
				Status:        database.VolumeStatusMOUNTED,
				ServerHost:    "hosts/hst_give",
				ClientHost:    "hosts/hst_take",
				StagingPath:   "/mnt/stage",
				TargetPaths:   datatypes.JSONSlice[string]{"/mnt/pod"},
				Transport:     datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
			})
			require.NoError(t, err)
			assert.Equal(t, []string{"zfs", "zfs-create", "publish", "authorize", "connect", "stage", "mount"}, steps)
		})
	})

	t.Run("probe errors and missing identifiers propagate instead of returning false", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		require.NoError(t, db.Create(&database.Host{
			ID:          "hst_noid",
			Name:        "hosts/hst_noid",
			Identifiers: datatypes.NewJSONSlice([]string{}),
			Role: datatypes.NewJSONType(database.HostRole{
				Type:   database.HostRoleTypeServer,
				Server: &database.HostRoleServer{Endpoint: "10.0.0.5"},
			}),
		}).Error)

		type probeCase struct {
			name string
			res  *libcommand.CommandResult
			err  error
		}
		badCases := []probeCase{
			{name: "exit 126", res: &libcommand.CommandResult{ExitCode: 126}, err: errors.New("permission denied")},
			{name: "exit 127", res: &libcommand.CommandResult{ExitCode: 127}, err: errors.New("not found")},
			{name: "nil result", res: nil, err: errors.New("transport drop")},
			{name: "exit 0 with err", res: &libcommand.CommandResult{ExitCode: 0}, err: errors.New("ssh drop")},
		}

		for _, tc := range badCases {
			t.Run("test -d/"+tc.name, func(t *testing.T) {
				builder := mockExecutorBuilder{
					build: func(_ *database.Host) (libcommand.Executor, error) {
						return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
							if strings.Contains(cmd, "test -d") {
								return tc.res, tc.err
							}
							return exitResult(0)
						}}, nil
					},
				}
				syncer := service.NewVolumeSyncer(db, builder, nil)
				err := syncer.Sync(ctx, &database.Volume{
					ID:         "vol_p",
					Status:     database.VolumeStatusPUBLISHED,
					ServerHost: "hosts/hst_give",
					Transport:  datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
				})
				require.Error(t, err)
			})

			t.Run("mountpoint/"+tc.name, func(t *testing.T) {
				builder := mockExecutorBuilder{
					build: func(_ *database.Host) (libcommand.Executor, error) {
						return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
							switch {
							case strings.Contains(cmd, "mountpoint -q"):
								return tc.res, tc.err
							case strings.Contains(cmd, "iscsiadm -m session"):
								return &libcommand.CommandResult{Stdout: "tcp: [1] 10.0.0.1:3260,1 iqn.2006-01.org.linux-iscsi.give:vol-p\n"}, nil
							default:
								return exitResult(0)
							}
						}}, nil
					},
				}
				syncer := service.NewVolumeSyncer(db, builder, nil)
				err := syncer.Sync(ctx, &database.Volume{
					ID:          "vol_p",
					Status:      database.VolumeStatusSTAGED,
					ServerHost:  "hosts/hst_give",
					ClientHost:  "hosts/hst_take",
					StagingPath: "/mnt/stage",
					Transport:   datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
				})
				require.Error(t, err)
			})

			t.Run("iscsiadm/"+tc.name, func(t *testing.T) {
				builder := mockExecutorBuilder{
					build: func(_ *database.Host) (libcommand.Executor, error) {
						return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
							if strings.Contains(cmd, "test -d") {
								return exitResult(0)
							}
							if strings.Contains(cmd, "iscsiadm -m session") {
								return tc.res, tc.err
							}
							return exitResult(0)
						}}, nil
					},
				}
				syncer := service.NewVolumeSyncer(db, builder, nil)
				err := syncer.Sync(ctx, &database.Volume{
					ID:         "vol_p",
					Status:     database.VolumeStatusCONNECTED,
					ServerHost: "hosts/hst_give",
					ClientHost: "hosts/hst_take",
					Transport:  datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
				})
				require.Error(t, err)
			})
		}

		// iscsiadm exit 1 (not 21) is an error.
		iscsiExit1 := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "test -d") {
						return exitResult(0)
					}
					if strings.Contains(cmd, "iscsiadm -m session") {
						return exitResult(1)
					}
					return exitResult(0)
				}}, nil
			},
		}
		require.Error(t, service.NewVolumeSyncer(db, iscsiExit1, nil).Sync(ctx, &database.Volume{
			ID:         "vol_p",
			Status:     database.VolumeStatusCONNECTED,
			ServerHost: "hosts/hst_give",
			ClientHost: "hosts/hst_take",
			Transport:  datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
		}))

		// nvme list-subsys exit 1, 127, nil result are errors.
		for _, tc := range []probeCase{
			{name: "exit 1", res: &libcommand.CommandResult{ExitCode: 1}, err: errors.New("exit 1")},
			{name: "exit 127", res: &libcommand.CommandResult{ExitCode: 127}, err: errors.New("not found")},
			{name: "nil result", res: nil, err: errors.New("drop")},
		} {
			nvmeBuilder := mockExecutorBuilder{
				build: func(_ *database.Host) (libcommand.Executor, error) {
					return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
						if strings.Contains(cmd, "test -d") {
							return exitResult(0)
						}
						if strings.Contains(cmd, "nvme list-subsys") {
							return tc.res, tc.err
						}
						return exitResult(0)
					}}, nil
				},
			}
			require.Error(t, service.NewVolumeSyncer(db, nvmeBuilder, nil).Sync(ctx, &database.Volume{
				ID:         "vol_p",
				Status:     database.VolumeStatusCONNECTED,
				ServerHost: "hosts/hst_give",
				ClientHost: "hosts/hst_take",
				Transport:  datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeNVMEOF_TCP}),
			}), tc.name)
		}

		// In-flight canceled ctx on test -d exit 1 must error (never treat as absent).
		testDCalled := false
		cancelCtx, cancelTestD := context.WithCancel(ctx)
		cancelBuilder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "zfs list") {
						return exitResult(0)
					}
					if strings.Contains(cmd, "test -d") {
						testDCalled = true
						cancelTestD()
						return exitResult(1)
					}
					return exitResult(0)
				}}, nil
			},
		}
		require.Error(t, service.NewVolumeSyncer(db, cancelBuilder, nil).Sync(cancelCtx, &database.Volume{
			ID:         "vol_p",
			Status:     database.VolumeStatusPUBLISHED,
			ServerHost: "hosts/hst_give",
			Transport:  datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
		}))
		assert.True(t, testDCalled, "expected test -d probe to execute before cancellation")

		// In-flight canceled ctx on iscsiadm -m session exit 21 must error.
		iscsiadmCalled := false
		iscsiCancelCtx, cancelIscsi := context.WithCancel(ctx)
		iscsiCancelBuilder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					switch {
					case strings.Contains(cmd, "zfs list"), strings.Contains(cmd, "test -d"):
						return exitResult(0)
					case strings.Contains(cmd, "iscsiadm -m session"):
						iscsiadmCalled = true
						cancelIscsi()
						return exitResult(21)
					default:
						return exitResult(0)
					}
				}}, nil
			},
		}
		require.Error(t, service.NewVolumeSyncer(db, iscsiCancelBuilder, nil).Sync(iscsiCancelCtx, &database.Volume{
			ID:         "vol_c",
			Status:     database.VolumeStatusCONNECTED,
			ServerHost: "hosts/hst_give",
			ClientHost: "hosts/hst_take",
			Transport:  datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
		}))
		assert.True(t, iscsiadmCalled, "expected iscsiadm probe to execute before cancellation")

		// Missing IQN/NQN fails getTargetID and getClientID.
		okBuilder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, _ string) (*libcommand.CommandResult, error) {
					return exitResult(0)
				}}, nil
			},
		}
		noIDSyncer := service.NewVolumeSyncer(db, okBuilder, nil)
		require.Error(t, noIDSyncer.Sync(ctx, &database.Volume{
			ID:         "vol_p",
			Status:     database.VolumeStatusPUBLISHED,
			ServerHost: "hosts/hst_noid",
			Transport:  datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
		}))
		require.Error(t, noIDSyncer.Sync(ctx, &database.Volume{
			ID:         "vol_p",
			Status:     database.VolumeStatusCONNECTED,
			ServerHost: "hosts/hst_give",
			ClientHost: "hosts/hst_noid",
			Transport:  datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeISCSI}),
		}))
	})
}

func TestSyncVolumeAndSyncVolumesConcurrency(t *testing.T) {
	ctx := context.Background()

	t.Run("SyncVolume serializes on per-volume lock and preserves cancellation code", func(t *testing.T) {
		db := openServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		require.NoError(t, db.Create(&database.Volume{
			ID:            "vol_sync_lock",
			Name:          "volumes/vol_sync_lock",
			DatasetID:     "tank/vol_sync_lock",
			CapacityBytes: 1024 * 1024,
			Status:        database.VolumeStatusINITIAL,
			ServerHost:    "hosts/hst_give",
		}).Error)

		entered := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(execCtx context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "test -d") {
						once.Do(func() { close(entered) })
						select {
						case <-release:
							return exitResult(1)
						case <-execCtx.Done():
							return nil, execCtx.Err()
						}
					}
					return exitResult(0)
				}}, nil
			},
		}
		coord := service.NewHostCoordinator()
		syncer := service.NewVolumeSyncer(db, builder, coord)
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, syncer, coord)

		done1 := make(chan error, 1)
		go func() {
			_, err := svc.SyncVolume(ctx, connect.NewRequest(&zfsilov1.SyncVolumeRequest{Id: "vol_sync_lock"}))
			done1 <- err
		}()
		<-entered

		waitCtx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
		defer cancel()
		_, err := svc.SyncVolume(waitCtx, connect.NewRequest(&zfsilov1.SyncVolumeRequest{Id: "vol_sync_lock"}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err))

		close(release)
		require.NoError(t, <-done1)

		// Context canceled inside s.syncer.Sync preserves CodeCanceled (not CodeInternal).
		liveCancelCtx, cancelLive := context.WithCancel(ctx)
		cancelBuilder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, _ string) (*libcommand.CommandResult, error) {
					cancelLive()
					return nil, context.Canceled
				}}, nil
			},
		}
		cancelSyncer := service.NewVolumeSyncer(db, cancelBuilder, nil)
		cancelSvc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, cancelBuilder, cancelSyncer, nil)
		_, err = cancelSvc.SyncVolume(liveCancelCtx, connect.NewRequest(&zfsilov1.SyncVolumeRequest{Id: "vol_sync_lock"}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeCanceled, connect.CodeOf(err))

		// Internal child context.DeadlineExceeded while caller ctx is active maps to CodeInternal.
		timeoutBuilder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, _ string) (*libcommand.CommandResult, error) {
					return nil, context.DeadlineExceeded
				}}, nil
			},
		}
		timeoutSyncer := service.NewVolumeSyncer(db, timeoutBuilder, nil)
		timeoutSvc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, timeoutBuilder, timeoutSyncer, nil)
		_, err = timeoutSvc.SyncVolume(ctx, connect.NewRequest(&zfsilov1.SyncVolumeRequest{Id: "vol_sync_lock"}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	})

	t.Run("SyncVolumes records internal DeadlineExceeded without exiting workers early", func(t *testing.T) {
		db := openFileServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		for i := range 6 {
			id := fmt.Sprintf("vol_to_%d", i)
			require.NoError(t, db.Create(&database.Volume{
				ID:            id,
				Name:          "volumes/" + id,
				DatasetID:     "tank/" + id,
				CapacityBytes: 1024 * 1024,
				Status:        database.VolumeStatusINITIAL,
				ServerHost:    "hosts/hst_give",
			}).Error)
		}

		var (
			mu        sync.Mutex
			attempted []string
		)
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "zfs list") {
						for i := range 6 {
							id := fmt.Sprintf("vol_to_%d", i)
							if strings.Contains(cmd, "tank/"+id) {
								mu.Lock()
								attempted = append(attempted, id)
								mu.Unlock()
								if i < 5 {
									return nil, context.DeadlineExceeded
								}
								return exitResult(0)
							}
						}
					}
					if strings.Contains(cmd, "test -d") {
						return exitResult(1)
					}
					return exitResult(0)
				}}, nil
			},
		}
		coord := service.NewHostCoordinator()
		syncer := service.NewVolumeSyncer(db, builder, coord)
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, syncer, coord)

		_, err := svc.SyncVolumes(ctx, connect.NewRequest(&zfsilov1.SyncVolumesRequest{}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeInternal, connect.CodeOf(err))
		assert.Len(t, attempted, 6, "workers must keep processing remaining volumes on child timeouts")
		for i := range 5 {
			assert.Contains(t, err.Error(), fmt.Sprintf("vol_to_%d", i))
		}
	})

	t.Run("SyncVolumes bounds concurrency to 4, skips deleted Volumes, and cancels immediately", func(t *testing.T) {
		db := openFileServiceTestDB(t)
		seedServerAndClientHosts(t, db)
		const total = 8
		for i := range total {
			id := fmt.Sprintf("vol_pool_%d", i)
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
		var deleteOnce sync.Once
		var (
			mu        sync.Mutex
			deleteErr error
			syncedIDs = make(map[string]bool)
		)
		builder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "zfs list") {
						for i := range total {
							id := fmt.Sprintf("vol_pool_%d", i)
							if strings.Contains(cmd, "tank/"+id) {
								mu.Lock()
								syncedIDs[id] = true
								mu.Unlock()
								break
							}
						}
						cur := inFlight.Add(1)
						for {
							prev := maxInFlight.Load()
							if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
								break
							}
						}
						deleteOnce.Do(func() {
							// Delete one volume after IDs have been listed so a worker skips it.
							err := db.Where("id = ?", "vol_pool_7").Delete(&database.Volume{}).Error
							mu.Lock()
							deleteErr = err
							mu.Unlock()
						})
						time.Sleep(30 * time.Millisecond)
						inFlight.Add(-1)
						return exitResult(0)
					}
					if strings.Contains(cmd, "test -d") {
						return exitResult(1)
					}
					return exitResult(0)
				}}, nil
			},
		}
		coord := service.NewHostCoordinator()
		syncer := service.NewVolumeSyncer(db, builder, coord)
		svc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, builder, syncer, coord)

		_, err := svc.SyncVolumes(ctx, connect.NewRequest(&zfsilov1.SyncVolumesRequest{}))
		require.NoError(t, err)
		require.NoError(t, deleteErr)
		assert.False(t, syncedIDs["vol_pool_7"], "expected deleted volume vol_pool_7 to be skipped")
		for i := range 7 {
			id := fmt.Sprintf("vol_pool_%d", i)
			assert.True(t, syncedIDs[id], "expected volume %s to be synced", id)
		}
		assert.Greater(t, maxInFlight.Load(), int32(1))
		assert.LessOrEqual(t, maxInFlight.Load(), int32(4))

		// Immediate ctx cancellation even when a worker is wedged ignoring ctx.
		wedgedEntered := make(chan struct{})
		wedgedRelease := make(chan struct{})
		t.Cleanup(func() { close(wedgedRelease) })
		var wedgedOnce sync.Once
		wedgedBuilder := mockExecutorBuilder{
			build: func(_ *database.Host) (libcommand.Executor, error) {
				return funcExecutor{fn: func(_ context.Context, cmd string) (*libcommand.CommandResult, error) {
					if strings.Contains(cmd, "test -d") {
						wedgedOnce.Do(func() { close(wedgedEntered) })
						<-wedgedRelease
						return nil, context.Canceled
					}
					return exitResult(0)
				}}, nil
			},
		}
		wedgedCoord := service.NewHostCoordinator()
		wedgedSyncer := service.NewVolumeSyncer(db, wedgedBuilder, wedgedCoord)
		wedgedSvc := service.NewVolumeService(db, &converterimpl.VolumeConverterImpl{}, wedgedBuilder, wedgedSyncer, wedgedCoord)

		cancelCtx, cancel := context.WithCancel(ctx)
		errCh := make(chan error, 1)
		go func() {
			_, syncErr := wedgedSvc.SyncVolumes(cancelCtx, connect.NewRequest(&zfsilov1.SyncVolumesRequest{}))
			errCh <- syncErr
		}()
		<-wedgedEntered
		cancel()

		select {
		case syncErr := <-errCh:
			require.Error(t, syncErr)
			assert.Equal(t, connect.CodeCanceled, connect.CodeOf(syncErr))
		case <-time.After(time.Second):
			t.Fatal("SyncVolumes did not return promptly on context cancellation with a wedged worker")
		}
	})
}
