package service

import (
	"context"
	"fmt"
	"time"

	"github.com/jovulic/zfsilo/app/internal/command"
	"github.com/jovulic/zfsilo/app/internal/command/fs"
	"github.com/jovulic/zfsilo/app/internal/command/iscsi"
	"github.com/jovulic/zfsilo/app/internal/command/literal"
	"github.com/jovulic/zfsilo/app/internal/command/mount"
	"github.com/jovulic/zfsilo/app/internal/command/nvmeof"
	"github.com/jovulic/zfsilo/app/internal/command/zfs"
	"github.com/jovulic/zfsilo/app/internal/database"
	libcommand "github.com/jovulic/zfsilo/lib/command"
	slogctx "github.com/veqryn/slog-context"
	"gorm.io/gorm"
)

type VolumeSyncer struct {
	database        *gorm.DB
	executorFactory command.ExecutorBuilder
	hostCoord       *HostCoordinator
}

func NewVolumeSyncer(
	database *gorm.DB,
	executorFactory command.ExecutorBuilder,
	hostCoord *HostCoordinator,
) *VolumeSyncer {
	if hostCoord == nil {
		hostCoord = NewHostCoordinator()
	}
	return &VolumeSyncer{
		database:        database,
		executorFactory: executorFactory,
		hostCoord:       hostCoord,
	}
}

func (s *VolumeSyncer) Sync(ctx context.Context, volumedb *database.Volume) error {
	// Pass 1: top-down teardown for layers above the persisted status.
	if !volumedb.IsMounted() {
		if err := s.syncMount(ctx, volumedb); err != nil {
			return fmt.Errorf("failed to sync mount: %w", err)
		}
	}
	if !volumedb.IsStaged() {
		if err := s.syncStage(ctx, volumedb); err != nil {
			return fmt.Errorf("failed to sync stage: %w", err)
		}
	}
	if !volumedb.IsConnected() {
		if err := s.syncConnect(ctx, volumedb); err != nil {
			return fmt.Errorf("failed to sync connect: %w", err)
		}
	}
	if !volumedb.IsPublished() {
		if err := s.syncPublish(ctx, volumedb); err != nil {
			return fmt.Errorf("failed to sync publish: %w", err)
		}
	}

	// Pass 2: bottom-up bring-up for layers up to the persisted status.
	if err := s.syncZFS(ctx, volumedb); err != nil {
		return fmt.Errorf("failed to sync zfs: %w", err)
	}
	if volumedb.IsPublished() {
		if err := s.syncPublish(ctx, volumedb); err != nil {
			return fmt.Errorf("failed to sync publish: %w", err)
		}
	}
	if volumedb.IsConnected() {
		if err := s.syncConnect(ctx, volumedb); err != nil {
			return fmt.Errorf("failed to sync connect: %w", err)
		}
	}
	if volumedb.IsStaged() {
		if err := s.syncStage(ctx, volumedb); err != nil {
			return fmt.Errorf("failed to sync stage: %w", err)
		}
	}
	if volumedb.IsMounted() {
		if err := s.syncMount(ctx, volumedb); err != nil {
			return fmt.Errorf("failed to sync mount: %w", err)
		}
	}

	return nil
}

func (s *VolumeSyncer) loadHost(ctx context.Context, hostID string) (*database.Host, error) {
	if hostID == "" {
		return nil, fmt.Errorf("host ID is empty")
	}
	// We search by name.
	host, err := gorm.G[*database.Host](s.database).Where("name = ?", hostID).First(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get host %s: %w", hostID, err)
	}
	return host, nil
}

func (s *VolumeSyncer) getExecutorForHost(ctx context.Context, hostID string) (libcommand.Executor, *database.Host, error) {
	host, err := s.loadHost(ctx, hostID)
	if err != nil {
		return nil, nil, err
	}
	executor, err := s.executorFactory.BuildExecutor(host)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to build executor for host %s: %w", hostID, err)
	}
	return executor, host, nil
}

func (s *VolumeSyncer) syncZFS(ctx context.Context, volumedb *database.Volume) error {
	if volumedb.ServerHost == "" {
		return nil
	}
	executor, _, err := s.getExecutorForHost(ctx, volumedb.ServerHost)
	if err != nil {
		return err
	}

	exists, err := zfs.With(executor).VolumeExists(ctx, zfs.VolumeExistsArguments{
		Name: volumedb.DatasetID,
	})
	if err != nil {
		return fmt.Errorf("failed to check volume existence: %w", err)
	}

	if exists {
		return nil
	}

	// Create ZFS volume.
	// NOTE: We only check for volume existence currently. In the future we might
	// want to also verify size etc.
	opts := make(map[string]string)
	for _, option := range volumedb.Options.Data() {
		opts[option.Key] = option.Value
	}
	err = zfs.With(executor).CreateVolume(ctx, zfs.CreateVolumeArguments{
		Name:    volumedb.DatasetID,
		Size:    uint64(volumedb.CapacityBytes),
		Options: opts,
		Sparse:  volumedb.Sparse,
	})
	if err != nil {
		return fmt.Errorf("failed to create zfs volume: %w", err)
	}

	return nil
}

func (s *VolumeSyncer) syncPublish(ctx context.Context, volumedb *database.Volume) error {
	if volumedb.ServerHost == "" {
		return nil
	}
	executor, host, err := s.getExecutorForHost(ctx, volumedb.ServerHost)
	if err != nil {
		return err
	}

	if volumedb.IsPublished() {
		transport := volumedb.Transport.Data()
		targetID, err := getTargetID(host, transport, volumedb.ID)
		if err != nil {
			return fmt.Errorf("failed to get target ID: %w", err)
		}

		unlockOS, err := s.hostCoord.LockHostOS(ctx, host.Name)
		if err != nil {
			return err
		}
		defer unlockOS()

		isPublished, err := checkTargetPublished(ctx, executor, transport.Type, targetID)
		if err != nil {
			return fmt.Errorf("failed to check target publish state: %w", err)
		}
		if !isPublished {
			slogctx.Info(ctx, "publishing volume during sync", "volumeId", volumedb.ID, "transport", transport.Type)
			switch transport.Type {
			case database.VolumeTransportTypeISCSI:
				err := iscsi.With(executor).PublishVolume(ctx, iscsi.PublishVolumeArguments{
					VolumeID:   volumedb.ID,
					DevicePath: volumedb.DevicePathZFS(),
					TargetIQN:  iscsi.IQN(targetID),
				})
				if err != nil {
					return fmt.Errorf("failed to publish iscsi volume: %w", err)
				}
			case database.VolumeTransportTypeNVMEOF_TCP:
				err := nvmeof.With(executor).PublishVolume(ctx, nvmeof.PublishVolumeArguments{
					VolumeID:   volumedb.ID,
					DevicePath: volumedb.DevicePathZFS(),
					TargetNQN:  nvmeof.NQN(targetID),
				})
				if err != nil {
					return fmt.Errorf("failed to publish nvmeof volume: %w", err)
				}
			case database.VolumeTransportTypeUNSPECIFIED:
				return fmt.Errorf("no transport specified for volume publish")
			default:
				return fmt.Errorf("no transport specified on volume")
			}
		}
		return nil
	}

	// For pinned unpublished Volumes, probe both deterministic IQN and NQN
	// targets regardless of Transport.Type to heal orphans left before Tx 2.
	unlockOS, err := s.hostCoord.LockHostOS(ctx, host.Name)
	if err != nil {
		return err
	}
	defer unlockOS()

	if targetIQN, err := host.VolumeIQN(volumedb.ID); err == nil {
		isPublished, err := checkTargetPublished(ctx, executor, database.VolumeTransportTypeISCSI, targetIQN)
		if err != nil {
			return fmt.Errorf("failed to check iscsi target publish state: %w", err)
		}
		if isPublished {
			slogctx.Info(ctx, "unpublishing orphaned iscsi volume during sync", "volumeId", volumedb.ID)
			err := iscsi.With(executor).UnpublishVolume(ctx, iscsi.UnpublishVolumeArguments{
				VolumeID:  volumedb.ID,
				TargetIQN: iscsi.IQN(targetIQN),
			})
			if err != nil {
				return fmt.Errorf("failed to unpublish iscsi volume: %w", err)
			}
		}
	}

	if targetNQN, err := host.VolumeNQN(volumedb.ID); err == nil {
		isPublished, err := checkTargetPublished(ctx, executor, database.VolumeTransportTypeNVMEOF_TCP, targetNQN)
		if err != nil {
			return fmt.Errorf("failed to check nvmeof target publish state: %w", err)
		}
		if isPublished {
			slogctx.Info(ctx, "unpublishing orphaned nvmeof volume during sync", "volumeId", volumedb.ID)
			err := nvmeof.With(executor).UnpublishVolume(ctx, nvmeof.UnpublishVolumeArguments{
				TargetNQN: nvmeof.NQN(targetNQN),
			})
			if err != nil {
				return fmt.Errorf("failed to unpublish nvmeof volume: %w", err)
			}
		}
	}

	return nil
}

func (s *VolumeSyncer) syncConnect(ctx context.Context, volumedb *database.Volume) error {
	if volumedb.ServerHost == "" || volumedb.ClientHost == "" {
		if volumedb.IsConnected() {
			return fmt.Errorf("connected volume %s is missing server_host or client_host", volumedb.ID)
		}
		return nil
	}
	publishExecutor, publishHost, err := s.getExecutorForHost(ctx, volumedb.ServerHost)
	if err != nil {
		return err
	}
	connectExecutor, connectHost, err := s.getExecutorForHost(ctx, volumedb.ClientHost)
	if err != nil {
		return err
	}

	transport := volumedb.Transport.Data()
	targetID, err := getTargetID(publishHost, transport, volumedb.ID)
	if err != nil {
		return fmt.Errorf("failed to get target ID: %w", err)
	}
	clientID, err := getClientID(connectHost, transport)
	if err != nil {
		return fmt.Errorf("failed to get client ID: %w", err)
	}
	targetAddress, targetPassword, err := getServerConnection(publishHost)
	if err != nil {
		return fmt.Errorf("failed to get server connection: %w", err)
	}
	initiatorPassword := connectHost.Key

	unlockOS, err := s.hostCoord.LockHostOS(ctx, publishHost.Name, connectHost.Name)
	if err != nil {
		return err
	}
	defer unlockOS()

	if volumedb.IsConnected() {
		// Reconcile authorization.
		isAuthorized, err := checkClientAuthorized(ctx, publishExecutor, transport.Type, targetID, clientID)
		if err != nil {
			return fmt.Errorf("failed to check client authorization: %w", err)
		}
		if !isAuthorized {
			slogctx.Info(ctx, "authorizing client during sync", "volumeId", volumedb.ID, "clientId", clientID)
			switch transport.Type {
			case database.VolumeTransportTypeISCSI:
				err := iscsi.With(publishExecutor).Authorize(ctx, iscsi.AuthorizeArguments{
					TargetIQN:         iscsi.IQN(targetID),
					InitiatorIQN:      iscsi.IQN(clientID),
					InitiatorPassword: initiatorPassword,
					TargetPassword:    targetPassword,
				})
				if err != nil {
					return fmt.Errorf("failed to authorize iscsi client: %w", err)
				}
			case database.VolumeTransportTypeNVMEOF_TCP:
				err := nvmeof.With(publishExecutor).Authorize(ctx, nvmeof.AuthorizeArguments{
					TargetNQN:         nvmeof.NQN(targetID),
					InitiatorNQN:      nvmeof.NQN(clientID),
					InitiatorPassword: initiatorPassword,
					TargetPassword:    targetPassword,
				})
				if err != nil {
					return fmt.Errorf("failed to authorize nvmeof client: %w", err)
				}
			case database.VolumeTransportTypeUNSPECIFIED:
				return fmt.Errorf("no transport specified for volume connect")
			default:
				return fmt.Errorf("no transport specified on volume")
			}
		}

		// Reconcile connection.
		isConnected, err := checkTargetConnected(ctx, connectExecutor, transport.Type, targetID)
		if err != nil {
			return fmt.Errorf("failed to check target connection: %w", err)
		}
		if !isConnected {
			slogctx.Info(ctx, "connecting volume during sync", "volumeId", volumedb.ID)
			switch transport.Type {
			case database.VolumeTransportTypeISCSI:
				err := iscsi.With(connectExecutor).ConnectTarget(ctx, iscsi.ConnectTargetArguments{
					TargetIQN:         iscsi.IQN(targetID),
					TargetAddress:     targetAddress,
					InitiatorIQN:      iscsi.IQN(clientID),
					InitiatorPassword: initiatorPassword,
					TargetPassword:    targetPassword,
				})
				if err != nil {
					return fmt.Errorf("failed to connect iscsi volume: %w", err)
				}
			case database.VolumeTransportTypeNVMEOF_TCP:
				err := nvmeof.With(connectExecutor).ConnectTarget(ctx, nvmeof.ConnectTargetArguments{
					TargetNQN:         nvmeof.NQN(targetID),
					TargetAddress:     targetAddress,
					InitiatorNQN:      nvmeof.NQN(clientID),
					InitiatorPassword: initiatorPassword,
					TargetPassword:    targetPassword,
				})
				if err != nil {
					return fmt.Errorf("failed to connect nvmeof volume: %w", err)
				}
			case database.VolumeTransportTypeUNSPECIFIED:
				return fmt.Errorf("no transport specified for volume connect")
			default:
				return fmt.Errorf("no transport specified on volume")
			}
		}
	} else {
		// Reconcile connection.
		isConnected, err := checkTargetConnected(ctx, connectExecutor, transport.Type, targetID)
		if err != nil {
			return fmt.Errorf("failed to check target connection: %w", err)
		}
		if isConnected {
			slogctx.Info(ctx, "disconnecting volume during sync", "volumeId", volumedb.ID)
			switch transport.Type {
			case database.VolumeTransportTypeISCSI:
				err := iscsi.With(connectExecutor).DisconnectTarget(ctx, iscsi.DisconnectTargetArguments{
					TargetIQN:     iscsi.IQN(targetID),
					TargetAddress: targetAddress,
				})
				if err != nil {
					return fmt.Errorf("failed to disconnect iscsi volume: %w", err)
				}
			case database.VolumeTransportTypeNVMEOF_TCP:
				err := nvmeof.With(connectExecutor).DisconnectTarget(ctx, nvmeof.DisconnectTargetArguments{
					TargetNQN: nvmeof.NQN(targetID),
				})
				if err != nil {
					return fmt.Errorf("failed to disconnect nvmeof volume: %w", err)
				}
			case database.VolumeTransportTypeUNSPECIFIED:
				return fmt.Errorf("no transport specified for volume disconnect")
			default:
				return fmt.Errorf("no transport specified on volume")
			}
		}

		// Reconcile authorization.
		isAuthorized, err := checkClientAuthorized(ctx, publishExecutor, transport.Type, targetID, clientID)
		if err != nil {
			return fmt.Errorf("failed to check client authorization: %w", err)
		}
		if isAuthorized {
			slogctx.Info(ctx, "unauthorizing client during sync", "volumeId", volumedb.ID, "clientId", clientID)
			switch transport.Type {
			case database.VolumeTransportTypeISCSI:
				err := iscsi.With(publishExecutor).Unauthorize(ctx, iscsi.UnauthorizeArguments{
					TargetIQN:    iscsi.IQN(targetID),
					InitiatorIQN: iscsi.IQN(clientID),
				})
				if err != nil {
					return fmt.Errorf("failed to unauthorize iscsi client: %w", err)
				}
			case database.VolumeTransportTypeNVMEOF_TCP:
				err := nvmeof.With(publishExecutor).Unauthorize(ctx, nvmeof.UnauthorizeArguments{
					TargetNQN:    nvmeof.NQN(targetID),
					InitiatorNQN: nvmeof.NQN(clientID),
				})
				if err != nil {
					return fmt.Errorf("failed to unauthorize nvmeof client: %w", err)
				}
			case database.VolumeTransportTypeUNSPECIFIED:
				return fmt.Errorf("no transport specified for volume disconnect")
			default:
				return fmt.Errorf("no transport specified on volume")
			}
		}
	}

	return nil
}

func (s *VolumeSyncer) syncStage(ctx context.Context, volumedb *database.Volume) error {
	if volumedb.ClientHost == "" || volumedb.StagingPath == "" {
		return nil
	}

	stagingPath := cleanPath(volumedb.StagingPath)

	connectExecutor, _, err := s.getExecutorForHost(ctx, volumedb.ClientHost)
	if err != nil {
		return err
	}

	isMounted, err := mount.With(connectExecutor).IsMounted(ctx, stagingPath)
	if err != nil {
		return fmt.Errorf("failed to check staging path mount: %w", err)
	}

	if volumedb.IsStaged() {
		if !isMounted {
			if volumedb.ServerHost == "" {
				return fmt.Errorf("staged volume %s is missing server_host", volumedb.ID)
			}
			slogctx.Info(ctx, "staging volume during sync", "volumeId", volumedb.ID, "stagingPath", stagingPath)

			publishHost, err := s.loadHost(ctx, volumedb.ServerHost)
			if err != nil {
				return err
			}
			targetID, err := getTargetID(publishHost, volumedb.Transport.Data(), volumedb.ID)
			if err != nil {
				return fmt.Errorf("failed to get target ID: %w", err)
			}
			targetAddress, _, err := getServerConnection(publishHost)
			if err != nil {
				return fmt.Errorf("failed to get server connection: %w", err)
			}
			devicePattern, err := volumedb.DevicePathClient(targetAddress, targetID)
			if err != nil {
				return fmt.Errorf("failed to get device path: %w", err)
			}
			devicePath, err := fs.With(connectExecutor).WaitForDevice(ctx, fs.WaitForDeviceArguments{
				Device:  devicePattern,
				Timeout: 30 * time.Second,
			})
			if err != nil {
				return fmt.Errorf("failed to wait for block device %s: %w", devicePattern, err)
			}

			if volumedb.Mode == database.VolumeModeFILESYSTEM {
				fsType, err := fs.With(connectExecutor).GetFSType(ctx, devicePath)
				if err != nil {
					return fmt.Errorf("failed to get filesystem type: %w", err)
				}
				if fsType == "" {
					err = fs.With(connectExecutor).Format(ctx, fs.FormatArguments{
						Device:        devicePath,
						WaitForDevice: false,
					})
					if err != nil {
						return fmt.Errorf("failed to format device: %w", err)
					}
				}
			}

			_, err = literal.With(connectExecutor).Run(ctx, fmt.Sprintf("mkdir -m 0750 -p %s", stagingPath))
			if err != nil {
				return fmt.Errorf("failed to create staging path: %w", err)
			}

			mountArgs := mount.MountArguments{
				SourcePath: devicePath,
				TargetPath: stagingPath,
			}
			if volumedb.Mode == database.VolumeModeFILESYSTEM {
				mountArgs.FSType = "ext4"
				mountArgs.Options = []string{"defaults"}
			} else {
				mountArgs.Options = []string{"bind"}
			}

			err = mount.With(connectExecutor).Mount(ctx, mountArgs)
			if err != nil {
				return fmt.Errorf("failed to stage volume: %w", err)
			}
		}
	} else if isMounted {
		slogctx.Info(ctx, "unstaging volume during sync", "volumeId", volumedb.ID)
		err := mount.With(connectExecutor).Umount(ctx, mount.UmountArguments{
			Path: stagingPath,
		})
		if err != nil {
			return fmt.Errorf("failed to unstage volume: %w", err)
		}
	}

	return nil
}

func (s *VolumeSyncer) syncMount(ctx context.Context, volumedb *database.Volume) error {
	if volumedb.ClientHost == "" || len(volumedb.TargetPaths) == 0 {
		return nil
	}

	connectExecutor, _, err := s.getExecutorForHost(ctx, volumedb.ClientHost)
	if err != nil {
		return err
	}

	if volumedb.IsMounted() {
		if volumedb.StagingPath == "" {
			return fmt.Errorf("mounted volume %s is missing staging_path", volumedb.ID)
		}
		stagingPath := cleanPath(volumedb.StagingPath)

		for _, rawTargetPath := range volumedb.TargetPaths {
			targetPath := cleanPath(rawTargetPath)
			isMounted, err := mount.With(connectExecutor).IsMounted(ctx, targetPath)
			if err != nil {
				return fmt.Errorf("failed to check mount path '%s': %w", targetPath, err)
			}
			if !isMounted {
				slogctx.Info(ctx, "mounting volume during sync", "volumeId", volumedb.ID, "targetPath", targetPath)

				if volumedb.Mode == database.VolumeModeBLOCK {
					_, err := literal.With(connectExecutor).Run(ctx, fmt.Sprintf("install -m 0644 /dev/null %s", targetPath))
					if err != nil {
						return fmt.Errorf("failed to touch mount path: %w", err)
					}
				} else {
					_, err := literal.With(connectExecutor).Run(ctx, fmt.Sprintf("mkdir -m 0750 -p %s", targetPath))
					if err != nil {
						return fmt.Errorf("failed to touch mount path: %w", err)
					}
				}

				err := mount.With(connectExecutor).Mount(ctx, mount.MountArguments{
					SourcePath: stagingPath,
					TargetPath: targetPath,
					Options:    []string{"bind"},
				})
				if err != nil {
					return fmt.Errorf("failed to bind mount volume: %w", err)
				}

				if volumedb.Mode == database.VolumeModeFILESYSTEM {
					_, err = literal.With(connectExecutor).Run(ctx, fmt.Sprintf("chmod 0777 %s", targetPath))
					if err != nil {
						return fmt.Errorf("failed to chmod mount path: %w", err)
					}
				}
			}
		}
	} else {
		for _, rawTargetPath := range volumedb.TargetPaths {
			targetPath := cleanPath(rawTargetPath)
			isMounted, err := mount.With(connectExecutor).IsMounted(ctx, targetPath)
			if err != nil {
				return fmt.Errorf("failed to check mount path '%s': %w", targetPath, err)
			}
			if isMounted {
				slogctx.Info(ctx, "unmounting volume during sync", "volumeId", volumedb.ID, "targetPath", targetPath)
				err := mount.With(connectExecutor).Umount(ctx, mount.UmountArguments{
					Path: targetPath,
				})
				if err != nil {
					return fmt.Errorf("failed to unmount volume: %w", err)
				}
			}
		}
	}

	return nil
}
