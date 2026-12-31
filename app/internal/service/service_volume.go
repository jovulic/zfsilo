package service

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	zfsilov1 "github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1"
	"github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1/zfsilov1connect"
	"github.com/jovulic/zfsilo/app/internal/command"
	"github.com/jovulic/zfsilo/app/internal/command/fs"
	"github.com/jovulic/zfsilo/app/internal/command/iscsi"
	"github.com/jovulic/zfsilo/app/internal/command/literal"
	"github.com/jovulic/zfsilo/app/internal/command/mount"
	"github.com/jovulic/zfsilo/app/internal/command/nvmeof"
	"github.com/jovulic/zfsilo/app/internal/command/zfs"
	converteriface "github.com/jovulic/zfsilo/app/internal/converter/iface"
	"github.com/jovulic/zfsilo/app/internal/database"
	libcommand "github.com/jovulic/zfsilo/lib/command"
	slogctx "github.com/veqryn/slog-context"
	structpb "google.golang.org/protobuf/types/known/structpb"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	listVolumesDefaultPageSize = 25
	listVolumeMaxPageSize      = 100
	detachedTxTimeout          = 5 * time.Second
	syncVolumesWorkerCount     = 4
)

// applyVolumeUpdate modifies an existing Volume object with fields from a
// protobuf Struct. It returns an error if any of the provided fields have an
// incorrect type.
func applyVolumeUpdate(
	existingVolume *zfsilov1.Volume,
	updates *structpb.Struct,
) error {
	if updates == nil || len(updates.GetFields()) == 0 {
		// Nothing to update.
		return nil
	}

	updateMap := updates.GetFields()

	// We loop over all fields explicitly handling any fields that can be
	// updated.
	for key, value := range updateMap {
		// We Use a switch to explicitly handle only the mutable fields.
		switch key {
		case "struct":
			nestedStruct, ok := value.GetKind().(*structpb.Value_StructValue)
			if !ok {
				return &FieldTypeError{
					FieldName:    key,
					ExpectedType: "object",
					ActualType:   fmt.Sprintf("%T", value.GetKind()),
				}
			}
			existingVolume.Struct = nestedStruct.StructValue
		case "capacity_bytes":
			numValue, ok := value.GetKind().(*structpb.Value_NumberValue)
			if !ok {
				return &FieldTypeError{
					FieldName:    key,
					ExpectedType: "number",
					ActualType:   fmt.Sprintf("%T", value.GetKind()),
				}
			}
			existingVolume.CapacityBytes = int64(numValue.NumberValue)
		case "options":
			listValue, ok := value.GetKind().(*structpb.Value_ListValue)
			if !ok {
				return &FieldTypeError{
					FieldName:    key,
					ExpectedType: "list",
					ActualType:   fmt.Sprintf("%T", value.GetKind()),
				}
			}

			newOptions := make([]*zfsilov1.Volume_Option, 0, len(listValue.ListValue.Values))
			for i, v := range listValue.ListValue.Values {
				structValue, ok := v.GetKind().(*structpb.Value_StructValue)
				if !ok {
					return &FieldTypeError{
						FieldName:    fmt.Sprintf("%s[%d]", key, i),
						ExpectedType: "object",
						ActualType:   fmt.Sprintf("%T", v.GetKind()),
					}
				}
				fields := structValue.StructValue.GetFields()
				newOptions = append(newOptions, &zfsilov1.Volume_Option{
					Key:   fields["key"].GetStringValue(),
					Value: fields["value"].GetStringValue(),
				})
			}
			existingVolume.Options = newOptions
		default:
			// Silently ignore immutable, read-only, or unknown fields.
			// skip
		}
	}

	return nil
}

func getTargetID(host *database.Host, transport database.VolumeTransport, volumeID string) (string, error) {
	switch transport.Type {
	case database.VolumeTransportTypeISCSI:
		return host.VolumeIQN(volumeID)
	case database.VolumeTransportTypeNVMEOF_TCP:
		return host.VolumeNQN(volumeID)
	case database.VolumeTransportTypeUNSPECIFIED:
		fallthrough
	default:
		return "", fmt.Errorf("unsupported transport for target ID: %v", transport.Type)
	}
}

func getClientID(host *database.Host, transport database.VolumeTransport) (string, error) {
	switch transport.Type {
	case database.VolumeTransportTypeISCSI:
		return host.IQN()
	case database.VolumeTransportTypeNVMEOF_TCP:
		return host.NQN()
	case database.VolumeTransportTypeUNSPECIFIED:
		fallthrough
	default:
		return "", fmt.Errorf("unsupported transport for client ID: %v", transport.Type)
	}
}

func getServerConnection(host *database.Host) (string, string, error) {
	if host == nil {
		return "", "", connect.NewError(connect.CodeInvalidArgument, errors.New("server host is required"))
	}
	role := host.Role.Data()
	if role.Type != database.HostRoleTypeServer {
		return "", "", connect.NewError(connect.CodeInvalidArgument, errors.New("host must have SERVER role"))
	}
	if role.Server == nil {
		return "", "", connect.NewError(connect.CodeInvalidArgument, errors.New("server host role configuration is missing"))
	}
	endpoint := strings.TrimSpace(role.Server.Endpoint)
	if endpoint == "" {
		return "", "", connect.NewError(connect.CodeInvalidArgument, errors.New("server host endpoint must not be empty"))
	}
	return endpoint, host.Key, nil
}

func apiTransportToDB(t zfsilov1.Volume_Transport) (database.VolumeTransportType, error) {
	switch t {
	case zfsilov1.Volume_TRANSPORT_ISCSI:
		return database.VolumeTransportTypeISCSI, nil
	case zfsilov1.Volume_TRANSPORT_NVMEOF_TCP:
		return database.VolumeTransportTypeNVMEOF_TCP, nil
	case zfsilov1.Volume_TRANSPORT_UNSPECIFIED:
		return database.VolumeTransportTypeUNSPECIFIED, nil
	default:
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported volume transport"))
	}
}

func extractTargetDetails(transport database.VolumeTransport) (string, string, string, error) {
	switch transport.Type {
	case database.VolumeTransportTypeISCSI:
		if transport.ISCSI == nil {
			return "", "", "", connect.NewError(connect.CodeInternal, errors.New("missing iscsi transport details"))
		}
		return transport.ISCSI.TargetIQN, transport.ISCSI.TargetAddress, transport.ISCSI.TargetPassword, nil
	case database.VolumeTransportTypeNVMEOF_TCP:
		if transport.NVMEOF == nil {
			return "", "", "", connect.NewError(connect.CodeInternal, errors.New("missing nvmeof transport details"))
		}
		return transport.NVMEOF.TargetNQN, transport.NVMEOF.TargetAddress, transport.NVMEOF.TargetPassword, nil
	case database.VolumeTransportTypeUNSPECIFIED:
		fallthrough
	default:
		return "", "", "", connect.NewError(connect.CodeInternal, errors.New("no transport specified on volume"))
	}
}

func extractInitiatorID(transport database.VolumeTransport) string {
	switch transport.Type {
	case database.VolumeTransportTypeISCSI:
		if transport.ISCSI != nil {
			return transport.ISCSI.InitiatorIQN
		}
	case database.VolumeTransportTypeNVMEOF_TCP:
		if transport.NVMEOF != nil {
			return transport.NVMEOF.InitiatorNQN
		}
	case database.VolumeTransportTypeUNSPECIFIED:
		// No initiator ID.
	}
	return ""
}

func unpublishOrphanTargets(ctx context.Context, executor libcommand.Executor, host *database.Host, volumeID string, hostCoord *HostCoordinator) error {
	unlockOS, err := hostCoord.LockHostOS(ctx, host.Name)
	if err != nil {
		return err
	}
	defer unlockOS()

	if targetIQN, err := host.VolumeIQN(volumeID); err == nil {
		isPublished, err := checkTargetPublished(ctx, executor, database.VolumeTransportTypeISCSI, targetIQN)
		if err != nil {
			return fmt.Errorf("failed to check iscsi target publish state: %w", err)
		}
		if isPublished {
			slogctx.Info(ctx, "unpublishing orphaned iscsi volume", "volumeId", volumeID)
			err := iscsi.With(executor).UnpublishVolume(ctx, iscsi.UnpublishVolumeArguments{
				VolumeID:  volumeID,
				TargetIQN: iscsi.IQN(targetIQN),
			})
			if err != nil {
				return fmt.Errorf("failed to unpublish iscsi volume: %w", err)
			}
		}
	}

	if targetNQN, err := host.VolumeNQN(volumeID); err == nil {
		isPublished, err := checkTargetPublished(ctx, executor, database.VolumeTransportTypeNVMEOF_TCP, targetNQN)
		if err != nil {
			return fmt.Errorf("failed to check nvmeof target publish state: %w", err)
		}
		if isPublished {
			slogctx.Info(ctx, "unpublishing orphaned nvmeof volume", "volumeId", volumeID)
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

func bestEffortUnauthorize(ctx context.Context, producerExecutor libcommand.Executor, transportType database.VolumeTransportType, volumeID, targetID, clientID string) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedTxTimeout)
	defer cancel()

	var unauthErr error
	switch transportType {
	case database.VolumeTransportTypeISCSI:
		unauthErr = iscsi.With(producerExecutor).Unauthorize(cleanupCtx, iscsi.UnauthorizeArguments{
			TargetIQN:    iscsi.IQN(targetID),
			InitiatorIQN: iscsi.IQN(clientID),
		})
	case database.VolumeTransportTypeNVMEOF_TCP:
		unauthErr = nvmeof.With(producerExecutor).Unauthorize(cleanupCtx, nvmeof.UnauthorizeArguments{
			TargetNQN:    nvmeof.NQN(targetID),
			InitiatorNQN: nvmeof.NQN(clientID),
		})
	case database.VolumeTransportTypeUNSPECIFIED:
		return
	}
	if unauthErr != nil {
		slogctx.Warn(cleanupCtx, "failed to unauthorize client during connect rollback", "volumeId", volumeID, slogctx.Err(unauthErr))
	}
}

func cleanPath(p string) string {
	if p == "" {
		return ""
	}
	return path.Clean(p)
}

func indexOfClean(slice []string, target string) int {
	for i, item := range slice {
		if cleanPath(item) == target {
			return i
		}
	}
	return -1
}

func checkConfigfsDir(ctx context.Context, executor libcommand.Executor, dirPath string) (bool, error) {
	result, err := literal.With(executor).RunResult(ctx, fmt.Sprintf("test -d '%s'", dirPath))
	if err != nil {
		if ctx.Err() == nil && result != nil && result.ExitCode == 1 {
			return false, nil
		}
		return false, fmt.Errorf("failed to check configfs path '%s': %w", dirPath, err)
	}
	if result == nil {
		return false, fmt.Errorf("failed to check configfs path '%s': nil result", dirPath)
	}
	if ctx.Err() != nil {
		return false, fmt.Errorf("failed to check configfs path '%s': %w", dirPath, ctx.Err())
	}
	return true, nil
}

func checkTargetPublished(ctx context.Context, executor libcommand.Executor, transportType database.VolumeTransportType, targetID string) (bool, error) {
	switch transportType {
	case database.VolumeTransportTypeISCSI:
		return checkConfigfsDir(ctx, executor, database.BuildDevicePathISCSIServer(targetID))
	case database.VolumeTransportTypeNVMEOF_TCP:
		return checkConfigfsDir(ctx, executor, database.BuildDevicePathNVMeOFServer(targetID))
	case database.VolumeTransportTypeUNSPECIFIED:
		fallthrough
	default:
		return false, fmt.Errorf("unsupported transport for target check: %s", transportType)
	}
}

func checkClientAuthorized(ctx context.Context, executor libcommand.Executor, transportType database.VolumeTransportType, targetID, clientID string) (bool, error) {
	switch transportType {
	case database.VolumeTransportTypeISCSI:
		return checkConfigfsDir(ctx, executor, fmt.Sprintf("/sys/kernel/config/target/iscsi/%s/tpgt_1/acls/%s", targetID, clientID))
	case database.VolumeTransportTypeNVMEOF_TCP:
		return checkConfigfsDir(ctx, executor, fmt.Sprintf("/sys/kernel/config/nvmet/subsystems/%s/allowed_hosts/%s", targetID, clientID))
	case database.VolumeTransportTypeUNSPECIFIED:
		fallthrough
	default:
		return false, fmt.Errorf("unsupported transport for authorization check: %s", transportType)
	}
}

func checkTargetConnected(ctx context.Context, executor libcommand.Executor, transportType database.VolumeTransportType, targetID string) (bool, error) {
	switch transportType {
	case database.VolumeTransportTypeISCSI:
		result, err := literal.With(executor).RunResult(ctx, "iscsiadm -m session")
		if err != nil {
			if ctx.Err() == nil && result != nil && result.ExitCode == 21 {
				return false, nil
			}
			return false, fmt.Errorf("failed to check iscsi sessions: %w", err)
		}
		if result == nil {
			return false, errors.New("failed to check iscsi sessions: nil result")
		}
		if ctx.Err() != nil {
			return false, fmt.Errorf("failed to check iscsi sessions: %w", ctx.Err())
		}
		for _, tok := range strings.Fields(result.Stdout) {
			if tok == targetID {
				return true, nil
			}
		}
		return false, nil
	case database.VolumeTransportTypeNVMEOF_TCP:
		result, err := literal.With(executor).RunResult(ctx, "nvme list-subsys")
		if err != nil {
			return false, fmt.Errorf("failed to check nvme subsystems: %w", err)
		}
		if result == nil {
			return false, errors.New("failed to check nvme subsystems: nil result")
		}
		if ctx.Err() != nil {
			return false, fmt.Errorf("failed to check nvme subsystems: %w", ctx.Err())
		}
		want := "NQN=" + targetID
		for _, tok := range strings.Fields(result.Stdout) {
			if tok == want {
				return true, nil
			}
		}
		return false, nil
	case database.VolumeTransportTypeUNSPECIFIED:
		fallthrough
	default:
		return false, fmt.Errorf("unsupported transport for connection check: %s", transportType)
	}
}

type VolumeService struct {
	zfsilov1connect.UnimplementedVolumeServiceHandler

	database        *gorm.DB
	converter       converteriface.VolumeConverter
	executorFactory command.ExecutorBuilder
	syncer          *VolumeSyncer
	volumeLocks     *keyedLock
	hostCoord       *HostCoordinator
}

func NewVolumeService(
	database *gorm.DB,
	converter converteriface.VolumeConverter,
	executorFactory command.ExecutorBuilder,
	syncer *VolumeSyncer,
	hostCoord *HostCoordinator,
) *VolumeService {
	if hostCoord == nil {
		hostCoord = NewHostCoordinator()
	}
	return &VolumeService{
		database:        database,
		converter:       converter,
		executorFactory: executorFactory,
		syncer:          syncer,
		volumeLocks:     newKeyedLock(),
		hostCoord:       hostCoord,
	}
}

func (s *VolumeService) GetVolume(ctx context.Context, req *connect.Request[zfsilov1.GetVolumeRequest]) (*connect.Response[zfsilov1.GetVolumeResponse], error) {
	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	volumeapi, err := s.converter.FromDBToAPI(volumedb)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}

	return connect.NewResponse(&zfsilov1.GetVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) ListVolumes(ctx context.Context, req *connect.Request[zfsilov1.ListVolumesRequest]) (*connect.Response[zfsilov1.ListVolumesResponse], error) {
	// Determine the offset and limit parameters.
	var offset, limit int

	pageSize := int(req.Msg.PageSize)
	if pageSize <= 0 {
		pageSize = listVolumesDefaultPageSize
	}
	if pageSize > listVolumeMaxPageSize {
		pageSize = listVolumeMaxPageSize
	}

	// The page token is empty on the first reuqest and populated on subsequent
	// requests.
	if req.Msg.PageToken == "" {
		offset = 0
		limit = pageSize
	} else {
		pageToken, err := UnmarshalPageToken(req.Msg.PageToken)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("failed to unmarshal page token: %w", err))
		}
		offset = pageToken.Offset
		limit = pageToken.Limit
	}

	// Execute the database query using the determined parameters.
	volumedbs, err := gorm.G[*database.Volume](s.database).
		Order("create_time desc").
		Offset(offset).
		Limit(limit).
		Find(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get volumes from database: %w", err))
	}

	// Convert database models to API models.
	volumeapis, err := s.converter.FromDBToAPIList(volumedbs)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to map database volumes to API: %w", err))
	}

	// Determine the next page token and build the response. If we are at the
	// limit, we might have another page. If we are below we are finished and do
	// not need to create a next page token.
	var nextPageTokenString string
	if len(volumeapis) == limit {
		nextPageToken := PageToken{
			Offset: offset + len(volumeapis),
			Limit:  limit,
		}
		tokenStr, err := nextPageToken.Marshal()
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to marshal next page token: %w", err))
		}
		nextPageTokenString = tokenStr
	}

	return connect.NewResponse(&zfsilov1.ListVolumesResponse{
		Volumes:       volumeapis,
		NextPageToken: nextPageTokenString,
	}), nil
}

func (s *VolumeService) CreateVolume(ctx context.Context, req *connect.Request[zfsilov1.CreateVolumeRequest]) (*connect.Response[zfsilov1.CreateVolumeResponse], error) {
	volumedb, err := s.converter.FromAPIToDB(req.Msg.Volume)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}

	volumedb.Status = database.VolumeStatusINITIAL
	volumedb.ServerHost = ""
	volumedb.ClientHost = ""
	volumedb.StagingPath = ""
	volumedb.TargetPaths = datatypes.JSONSlice[string]{}

	err = s.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Create database entry.
		err := gorm.G[*database.Volume](tx).Create(ctx, &volumedb)
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		// Check for specific database errors to return correct connect codes.
		// NOTE: GORM with SQLite may not always return ErrDuplicatedKey as a
		// wrapped error, so we also check the message.
		if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("volume already exists"))
		}
		// Return internal error for other DB errors.
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to create volume: %w", err))
	}

	volumeapi, err := s.converter.FromDBToAPI(volumedb)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}

	return connect.NewResponse(&zfsilov1.CreateVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) UpdateVolume(ctx context.Context, req *connect.Request[zfsilov1.UpdateVolumeRequest]) (*connect.Response[zfsilov1.UpdateVolumeResponse], error) {
	idValue := req.Msg.Volume.GetFields()["id"]
	if idValue == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume id must be defined"))
	}
	id := idValue.GetStringValue()

	unlock, err := s.volumeLocks.lock(ctx, id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	var volumedb *database.Volume
	err = s.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		volumedb, err = gorm.G[*database.Volume](tx).Where("id = ?", id).First(ctx)
		if err != nil {
			return err
		}

		existingStruct, err := converteriface.ConvertFromJSONToStruct(volumedb.Struct)
		if err != nil {
			return connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume struct: %w", err))
		}
		scratch := &zfsilov1.Volume{
			Struct:        existingStruct,
			CapacityBytes: volumedb.CapacityBytes,
			Options:       converteriface.ConvertVolumeOptionsFromDBToAPI(volumedb.Options),
		}

		if err := applyVolumeUpdate(scratch, req.Msg.Volume); err != nil {
			var errField *FieldTypeError
			if errors.As(err, &errField) {
				return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("failed to update volume: %w", errField))
			}
			return connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to apply update to volume: %w", err))
		}

		updatedStruct, err := converteriface.ConvertFromStructToJSON(scratch.Struct)
		if err != nil {
			return connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume struct: %w", err))
		}
		volumedb.Struct = updatedStruct
		volumedb.CapacityBytes = scratch.CapacityBytes
		volumedb.Options = converteriface.ConvertVolumeOptionsFromAPIToDB(scratch.Options)

		// NOTE: We do not run the subsequent ZFS/rescan/resize calls inside the
		// transaction as we have not written rollback capability currently.
		rows, err := gorm.G[*database.Volume](tx).Select("struct", "capacity_bytes", "options").Updates(ctx, volumedb)
		if err != nil {
			return fmt.Errorf("failed to update volume in database: %w", err)
		}
		if rows == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	if err != nil {
		if code := connect.CodeOf(err); code != connect.CodeUnknown {
			return nil, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to update volume: %w", err))
	}

	// If the volume has a publish host, we update the ZFS properties.
	var publishHost *database.Host
	if volumedb.ServerHost != "" {
		var executor libcommand.Executor
		executor, publishHost, err = s.getExecutorForHost(ctx, s.database, volumedb.ServerHost)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get producer executor: %w", err))
		}

		shouldSet := true
		if volumedb.Status == database.VolumeStatusINITIAL {
			exists, err := zfs.With(executor).VolumeExists(ctx, zfs.VolumeExistsArguments{
				Name: volumedb.DatasetID,
			})
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check zfs volume on producer: %w", err))
			}
			shouldSet = exists
		}

		if shouldSet {
			// We update the size of the volume by zfs set.
			err = zfs.With(executor).SetProperty(ctx, zfs.SetPropertyArguments{
				Name:          volumedb.DatasetID,
				PropertyKey:   "volsize",
				PropertyValue: fmt.Sprintf("%d", volumedb.CapacityBytes),
			})
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to update volume size on producer: %w", err))
			}

			// We update the options by zfs set.
			for _, opt := range volumedb.Options.Data() {
				err = zfs.With(executor).SetProperty(ctx, zfs.SetPropertyArguments{
					Name:          volumedb.DatasetID,
					PropertyKey:   opt.Key,
					PropertyValue: opt.Value,
				})
				if err != nil {
					return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to update volume property %s on producer: %w", opt.Key, err))
				}
			}
		}
	}

	// We check if the volume has been connected, and if it has, we need to issue
	// a refresh on the consumer.
	if volumedb.IsConnected() && volumedb.ClientHost != "" {
		consumeExecutor, _, err := s.getExecutorForHost(ctx, s.database, volumedb.ClientHost)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get consumer executor: %w", err))
		}

		if publishHost == nil {
			publishHost, err = s.loadHost(ctx, s.database, volumedb.ServerHost)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get publish host: %w", err))
			}
		}

		transport := volumedb.Transport.Data()

		targetID, err := getTargetID(publishHost, transport, volumedb.ID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get target ID: %w", err))
		}

		targetAddress, _, err := getServerConnection(publishHost)
		if err != nil {
			return nil, err
		}

		switch transport.Type {
		case database.VolumeTransportTypeISCSI:
			err = iscsi.With(consumeExecutor).RescanTarget(ctx, iscsi.RescanTargetArguments{
				TargetIQN:     iscsi.IQN(targetID),
				TargetAddress: targetAddress,
			})
		case database.VolumeTransportTypeNVMEOF_TCP:
			err = nvmeof.With(consumeExecutor).RescanTarget(ctx, nvmeof.RescanTargetArguments{
				TargetNQN: nvmeof.NQN(targetID),
			})
		case database.VolumeTransportTypeUNSPECIFIED:
			fallthrough
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("no transport specified on volume"))
		}
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to perform rescan on consumer: %w", err))
		}

		// If the mode is filesystem we also need to resize the filesystem.
		if volumedb.Mode == database.VolumeModeFILESYSTEM {
			devicePattern, err := volumedb.DevicePathClient(targetAddress, targetID)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get device path: %w", err))
			}
			devicePath, err := fs.With(consumeExecutor).ResolveDevice(ctx, devicePattern)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to resolve device path %s: %w", devicePattern, err))
			}
			err = fs.With(consumeExecutor).Resize(ctx, fs.ResizeArguments{
				Device: devicePath,
			})
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to perform resize on consumer: %w", err))
			}
		}
	}

	volumeapi, err := s.converter.FromDBToAPI(volumedb)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}

	return connect.NewResponse(&zfsilov1.UpdateVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) DeleteVolume(ctx context.Context, req *connect.Request[zfsilov1.DeleteVolumeRequest]) (*connect.Response[zfsilov1.DeleteVolumeResponse], error) {
	unlock, err := s.volumeLocks.lock(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	volumedb, err := gorm.G[*database.Volume](s.database).
		Select("id", "status", "server_host", "dataset_id", "update_time").
		Where("id = ?", req.Msg.Id).
		First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	switch {
	case volumedb.IsMounted():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is mounted"))
	case volumedb.IsStaged():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is staged"))
	case volumedb.IsConnected():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is connected"))
	case volumedb.IsPublished():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is published"))
	}

	expectedUpdateTime := volumedb.UpdateTime

	if volumedb.ServerHost == "" {
		err = s.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			current, err := gorm.G[*database.Volume](tx).
				Select("id", "status", "server_host", "dataset_id", "update_time").
				Where("id = ?", req.Msg.Id).
				First(ctx)
			if err != nil {
				return err
			}
			if !current.UpdateTime.Equal(expectedUpdateTime) || current.Status != database.VolumeStatusINITIAL || current.ServerHost != "" {
				return connect.NewError(connect.CodeAborted, errors.New("volume was modified concurrently"))
			}

			rows, err := gorm.G[*database.Volume](tx).Where("id = ?", req.Msg.Id).Delete(ctx)
			if err != nil {
				return err
			}
			if rows == 0 {
				return gorm.ErrRecordNotFound
			}
			return nil
		})
	} else {
		executor, serverHost, hostErr := s.getExecutorForHost(ctx, s.database, volumedb.ServerHost)
		if hostErr != nil {
			if code := connect.CodeOf(hostErr); code != connect.CodeUnknown {
				return nil, hostErr
			}
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get producer executor: %w", hostErr))
		}
		if cleanupErr := unpublishOrphanTargets(ctx, executor, serverHost, volumedb.ID, s.hostCoord); cleanupErr != nil {
			if code := connect.CodeOf(cleanupErr); code != connect.CodeUnknown {
				return nil, cleanupErr
			}
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to unpublish orphaned targets: %w", cleanupErr))
		}
		if destroyErr := zfs.With(executor).DestroyVolume(ctx, zfs.DestroyVolumeArguments{
			Name: volumedb.DatasetID,
		}); destroyErr != nil {
			if strings.Contains(destroyErr.Error(), "dataset is busy") {
				return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("dataset is busy: %w", destroyErr))
			}
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to destroy zfs volume: %w", destroyErr))
		}

		txCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedTxTimeout)
		defer cancel()

		err = s.database.WithContext(txCtx).Transaction(func(tx *gorm.DB) error {
			current, err := gorm.G[*database.Volume](tx).
				Select("id", "status", "server_host", "dataset_id", "update_time").
				Where("id = ?", req.Msg.Id).
				First(txCtx)
			if err != nil {
				return err
			}
			if !current.UpdateTime.Equal(expectedUpdateTime) || current.Status != database.VolumeStatusINITIAL {
				return connect.NewError(connect.CodeAborted, errors.New("volume was modified concurrently"))
			}

			rows, err := gorm.G[*database.Volume](tx).Where("id = ?", req.Msg.Id).Delete(txCtx)
			if err != nil {
				return err
			}
			if rows == 0 {
				return gorm.ErrRecordNotFound
			}
			return nil
		})
	}
	if err != nil {
		if code := connect.CodeOf(err); code != connect.CodeUnknown {
			return nil, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to delete volume: %w", err))
	}

	return connect.NewResponse(&zfsilov1.DeleteVolumeResponse{}), nil
}

func (s *VolumeService) PublishVolume(ctx context.Context, req *connect.Request[zfsilov1.PublishVolumeRequest]) (*connect.Response[zfsilov1.PublishVolumeResponse], error) {
	unlock, err := s.volumeLocks.lock(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// Phase 1: read-only lookup and exact check ordering.
	// Note: InvalidArgument messages in PublishVolume and getServerConnection
	// MUST NOT contain the lowercase substring "id" because csi's isErrorID
	// rewrites matching InvalidArgument errors to NotFound.
	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	if volumedb.IsPublished() {
		if req.Msg.ServerHost != "" && volumedb.ServerHost != req.Msg.ServerHost {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is already published on a different server host"))
		}
		if req.Msg.Transport != zfsilov1.Volume_TRANSPORT_UNSPECIFIED {
			reqTransport, err := apiTransportToDB(req.Msg.Transport)
			if err != nil {
				return nil, err
			}
			if volumedb.Transport.Data().Type != reqTransport {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is already published with a different transport"))
			}
		}
		volumeapi, err := s.converter.FromDBToAPI(volumedb)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
		}
		return connect.NewResponse(&zfsilov1.PublishVolumeResponse{Volume: volumeapi}), nil
	}

	if req.Msg.ServerHost == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("server host must not be empty"))
	}
	if volumedb.ServerHost != "" && volumedb.ServerHost != req.Msg.ServerHost {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("volume is already pinned to server host %s", volumedb.ServerHost))
	}

	var transportType database.VolumeTransportType
	if req.Msg.Transport != zfsilov1.Volume_TRANSPORT_UNSPECIFIED {
		transportType, err = apiTransportToDB(req.Msg.Transport)
		if err != nil {
			return nil, err
		}
	} else {
		storedType := volumedb.Transport.Data().Type
		if storedType == database.VolumeTransportTypeISCSI || storedType == database.VolumeTransportTypeNVMEOF_TCP {
			transportType = storedType
		} else {
			transportType = database.VolumeTransportTypeISCSI
		}
	}

	// Preflight validation and SSH reachability check before pinning server_host.
	serverHost, err := s.loadHost(ctx, s.database, req.Msg.ServerHost)
	if err != nil {
		return nil, err
	}
	expectedServerUpdateTime := serverHost.UpdateTime
	targetAddress, targetPassword, err := getServerConnection(serverHost)
	if err != nil {
		return nil, err
	}
	targetID, err := getTargetID(serverHost, database.VolumeTransport{Type: transportType}, volumedb.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to generate target ID: %w", err))
	}
	executor, err := s.executorFactory.BuildExecutor(serverHost)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to build executor for host %s: %w", req.Msg.ServerHost, err))
	}
	exists, err := zfs.With(executor).VolumeExists(ctx, zfs.VolumeExistsArguments{
		Name: volumedb.DatasetID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check zfs volume: %w", err))
	}

	expectedUpdateTime := volumedb.UpdateTime
	newlyPinned := volumedb.ServerHost == ""

	if newlyPinned {
		err = s.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			pinHost, err := s.loadHost(ctx, tx, req.Msg.ServerHost)
			if err != nil {
				return err
			}
			if _, _, err := getServerConnection(pinHost); err != nil {
				return err
			}
			if !pinHost.UpdateTime.Equal(expectedServerUpdateTime) {
				return connect.NewError(connect.CodeAborted, errors.New("server host was modified concurrently"))
			}
			current, err := gorm.G[*database.Volume](tx).Where("id = ?", volumedb.ID).First(ctx)
			if err != nil {
				return err
			}
			if !current.UpdateTime.Equal(expectedUpdateTime) || current.Status != database.VolumeStatusINITIAL || current.ServerHost != "" {
				return connect.NewError(connect.CodeAborted, errors.New("volume was modified concurrently"))
			}
			current.ServerHost = req.Msg.ServerHost
			rows, err := gorm.G[*database.Volume](tx).Select("server_host").Updates(ctx, current)
			if err != nil {
				return fmt.Errorf("failed to pin volume server host: %w", err)
			}
			if rows == 0 {
				return gorm.ErrRecordNotFound
			}
			refreshed, err := gorm.G[*database.Volume](tx).Select("update_time").Where("id = ?", volumedb.ID).First(ctx)
			if err != nil {
				return fmt.Errorf("failed to reload volume update time: %w", err)
			}
			expectedUpdateTime = refreshed.UpdateTime
			return nil
		})
		if err != nil {
			if code := connect.CodeOf(err); code != connect.CodeUnknown {
				return nil, err
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
			}
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to pin volume: %w", err))
		}
	}

	// OS execution outside any SQLite transaction.
	if !exists {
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
			if newlyPinned {
				stillExists, checkErr := zfs.With(executor).VolumeExists(ctx, zfs.VolumeExistsArguments{
					Name: volumedb.DatasetID,
				})
				if checkErr == nil && !stillExists {
					unpinCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedTxTimeout)
					unpinErr := s.database.WithContext(unpinCtx).Transaction(func(tx *gorm.DB) error {
						current, err := gorm.G[*database.Volume](tx).Where("id = ?", volumedb.ID).First(unpinCtx)
						if err != nil {
							return err
						}
						if !current.UpdateTime.Equal(expectedUpdateTime) || current.Status != database.VolumeStatusINITIAL {
							return nil
						}
						current.ServerHost = ""
						rows, err := gorm.G[*database.Volume](tx).Select("server_host").Updates(unpinCtx, current)
						if err != nil {
							return err
						}
						if rows == 0 {
							return gorm.ErrRecordNotFound
						}
						return nil
					})
					cancel()
					if unpinErr != nil {
						slogctx.Warn(ctx, "failed to unpin volume after confirmed zfs create failure", "volumeId", volumedb.ID, slogctx.Err(unpinErr))
					}
				}
			}
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to create zfs volume: %w", err))
		}
	}

	unlockOS, err := s.hostCoord.LockHostOS(ctx, serverHost.Name)
	if err != nil {
		return nil, err
	}
	isPublished, probeErr := checkTargetPublished(ctx, executor, transportType, targetID)
	if probeErr != nil {
		unlockOS()
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check published target: %w", probeErr))
	}
	if !isPublished {
		switch transportType {
		case database.VolumeTransportTypeISCSI:
			err = iscsi.With(executor).PublishVolume(ctx, iscsi.PublishVolumeArguments{
				VolumeID:   volumedb.ID,
				DevicePath: fmt.Sprintf("/dev/zvol/%s", volumedb.DatasetID),
				TargetIQN:  iscsi.IQN(targetID),
			})
		case database.VolumeTransportTypeNVMEOF_TCP:
			err = nvmeof.With(executor).PublishVolume(ctx, nvmeof.PublishVolumeArguments{
				VolumeID:   volumedb.ID,
				DevicePath: fmt.Sprintf("/dev/zvol/%s", volumedb.DatasetID),
				TargetNQN:  nvmeof.NQN(targetID),
			})
		case database.VolumeTransportTypeUNSPECIFIED:
			fallthrough
		default:
			err = errors.New("no transport specified on volume")
		}
	}
	unlockOS()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to publish volume: %w", err))
	}

	// Tx 2: short detached optimistic commit.
	transport := database.VolumeTransport{Type: transportType}
	switch transportType {
	case database.VolumeTransportTypeISCSI:
		transport.ISCSI = &database.VolumeTransportISCSI{
			TargetAddress:  targetAddress,
			TargetIQN:      targetID,
			TargetPassword: targetPassword,
		}
	case database.VolumeTransportTypeNVMEOF_TCP:
		transport.NVMEOF = &database.VolumeTransportNVMEOF{
			TargetAddress:  targetAddress,
			TargetNQN:      targetID,
			TargetPassword: targetPassword,
		}
	case database.VolumeTransportTypeUNSPECIFIED:
		return nil, connect.NewError(connect.CodeInternal, errors.New("no transport specified for publish"))
	}

	updated, err := s.commitVolumeTx(ctx, volumedb.ID, expectedUpdateTime, func(tx *gorm.DB, txCtx context.Context, current *database.Volume) error {
		freshServer, err := s.loadHost(txCtx, tx, req.Msg.ServerHost)
		if err != nil {
			return err
		}
		if _, _, err := getServerConnection(freshServer); err != nil {
			return err
		}
		if !freshServer.UpdateTime.Equal(expectedServerUpdateTime) {
			return connect.NewError(connect.CodeAborted, errors.New("server host was modified concurrently"))
		}
		current.Transport = datatypes.NewJSONType(transport)
		current.ServerHost = req.Msg.ServerHost
		current.Status = database.VolumeStatusPUBLISHED
		return nil
	})
	if err != nil {
		if code := connect.CodeOf(err); code != connect.CodeUnknown {
			return nil, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to publish volume: %w", err))
	}

	volumeapi, err := s.converter.FromDBToAPI(updated)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}
	return connect.NewResponse(&zfsilov1.PublishVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) UnpublishVolume(ctx context.Context, req *connect.Request[zfsilov1.UnpublishVolumeRequest]) (*connect.Response[zfsilov1.UnpublishVolumeResponse], error) {
	unlock, err := s.volumeLocks.lock(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// Phase 1: read-only lookup and highest-to-lowest state checks.
	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	switch {
	case volumedb.IsMounted():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is mounted"))
	case volumedb.IsStaged():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is staged"))
	case volumedb.IsConnected():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is connected"))
	case !volumedb.IsPublished():
		volumeapi, err := s.converter.FromDBToAPI(volumedb)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
		}
		return connect.NewResponse(&zfsilov1.UnpublishVolumeResponse{Volume: volumeapi}), nil
	}

	expectedUpdateTime := volumedb.UpdateTime
	executor, host, err := s.getExecutorForHost(ctx, s.database, volumedb.ServerHost)
	if err != nil {
		return nil, err
	}

	previousTransport := volumedb.Transport.Data()
	targetID, _, _, extractErr := extractTargetDetails(previousTransport)
	if extractErr != nil || targetID == "" {
		targetID, err = getTargetID(host, previousTransport, volumedb.ID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to generate target ID: %w", err))
		}
	}

	// OS execution outside any SQLite transaction.
	unlockOS, err := s.hostCoord.LockHostOS(ctx, host.Name)
	if err != nil {
		return nil, err
	}
	isPublished, probeErr := checkTargetPublished(ctx, executor, previousTransport.Type, targetID)
	if probeErr != nil {
		unlockOS()
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check published target: %w", probeErr))
	}
	if isPublished {
		switch previousTransport.Type {
		case database.VolumeTransportTypeISCSI:
			err = iscsi.With(executor).UnpublishVolume(ctx, iscsi.UnpublishVolumeArguments{
				VolumeID:  volumedb.ID,
				TargetIQN: iscsi.IQN(targetID),
			})
		case database.VolumeTransportTypeNVMEOF_TCP:
			err = nvmeof.With(executor).UnpublishVolume(ctx, nvmeof.UnpublishVolumeArguments{
				TargetNQN: nvmeof.NQN(targetID),
			})
		case database.VolumeTransportTypeUNSPECIFIED:
			fallthrough
		default:
			err = errors.New("no transport specified on volume")
		}
	}
	unlockOS()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to unpublish volume: %w", err))
	}

	// Tx 2: short detached optimistic commit keeping ServerHost pinned.
	updated, err := s.commitVolumeTx(ctx, volumedb.ID, expectedUpdateTime, func(_ *gorm.DB, _ context.Context, current *database.Volume) error {
		current.Transport = datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeUNSPECIFIED})
		current.Status = database.VolumeStatusINITIAL
		return nil
	})
	if err != nil {
		if code := connect.CodeOf(err); code != connect.CodeUnknown {
			return nil, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to unpublish volume: %w", err))
	}

	volumeapi, err := s.converter.FromDBToAPI(updated)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}
	return connect.NewResponse(&zfsilov1.UnpublishVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) ConnectVolume(ctx context.Context, req *connect.Request[zfsilov1.ConnectVolumeRequest]) (*connect.Response[zfsilov1.ConnectVolumeResponse], error) {
	unlock, err := s.volumeLocks.lock(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// Phase 1: read-only lookup and exact check ordering.
	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	if !volumedb.IsPublished() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not published"))
	}
	if volumedb.IsConnected() {
		if volumedb.ClientHost != req.Msg.ClientHost {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("volume is already connected to client host %s", volumedb.ClientHost))
		}
		volumeapi, err := s.converter.FromDBToAPI(volumedb)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
		}
		return connect.NewResponse(&zfsilov1.ConnectVolumeResponse{Volume: volumeapi}), nil
	}

	expectedUpdateTime := volumedb.UpdateTime

	// Level 2: guard CLIENT Host deletion against in-flight attachment.
	releaseAttach, err := s.hostCoord.AcquireAttach(ctx, req.Msg.ClientHost)
	if err != nil {
		return nil, err
	}
	defer releaseAttach()

	clientHost, err := s.loadHost(ctx, s.database, req.Msg.ClientHost)
	if err != nil {
		return nil, err
	}
	if clientHost.Role.Data().Type != database.HostRoleTypeClient {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("host must have CLIENT role"))
	}
	expectedClientUpdateTime := clientHost.UpdateTime
	consumerPassword := clientHost.Key

	serverHost, err := s.loadHost(ctx, s.database, volumedb.ServerHost)
	if err != nil {
		return nil, err
	}

	transport := volumedb.Transport.Data()
	targetID, targetAddress, targetPassword, err := extractTargetDetails(transport)
	if err != nil {
		return nil, err
	}

	clientID, err := getClientID(clientHost, transport)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get client ID: %w", err))
	}

	producerExecutor, err := s.executorFactory.BuildExecutor(serverHost)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to build executor for host %s: %w", serverHost.Name, err))
	}
	consumerExecutor, err := s.executorFactory.BuildExecutor(clientHost)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to build executor for host %s: %w", clientHost.Name, err))
	}

	// Level 3: OS execution outside any SQLite transaction under sorted host OS locks.
	unlockOS, err := s.hostCoord.LockHostOS(ctx, serverHost.Name, clientHost.Name)
	if err != nil {
		return nil, err
	}
	isAuthorized, probeErr := checkClientAuthorized(ctx, producerExecutor, transport.Type, targetID, clientID)
	if probeErr != nil {
		unlockOS()
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check client authorization: %w", probeErr))
	}
	if !isAuthorized {
		switch transport.Type {
		case database.VolumeTransportTypeISCSI:
			err = iscsi.With(producerExecutor).Authorize(ctx, iscsi.AuthorizeArguments{
				TargetIQN:         iscsi.IQN(targetID),
				TargetPassword:    targetPassword,
				InitiatorIQN:      iscsi.IQN(clientID),
				InitiatorPassword: consumerPassword,
			})
		case database.VolumeTransportTypeNVMEOF_TCP:
			err = nvmeof.With(producerExecutor).Authorize(ctx, nvmeof.AuthorizeArguments{
				TargetNQN:         nvmeof.NQN(targetID),
				TargetPassword:    targetPassword,
				InitiatorNQN:      nvmeof.NQN(clientID),
				InitiatorPassword: consumerPassword,
			})
		case database.VolumeTransportTypeUNSPECIFIED:
			fallthrough
		default:
			err = errors.New("no transport specified on volume")
		}
		if err != nil {
			unlockOS()
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to authorize client: %w", err))
		}
	}

	isConnected, probeErr := checkTargetConnected(ctx, consumerExecutor, transport.Type, targetID)
	if probeErr != nil {
		bestEffortUnauthorize(ctx, producerExecutor, transport.Type, volumedb.ID, targetID, clientID)
		unlockOS()
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check target connection: %w", probeErr))
	}
	if !isConnected {
		switch transport.Type {
		case database.VolumeTransportTypeISCSI:
			err = iscsi.With(consumerExecutor).ConnectTarget(ctx, iscsi.ConnectTargetArguments{
				TargetAddress:     targetAddress,
				TargetIQN:         iscsi.IQN(targetID),
				TargetPassword:    targetPassword,
				InitiatorIQN:      iscsi.IQN(clientID),
				InitiatorPassword: consumerPassword,
			})
		case database.VolumeTransportTypeNVMEOF_TCP:
			err = nvmeof.With(consumerExecutor).ConnectTarget(ctx, nvmeof.ConnectTargetArguments{
				TargetAddress:     targetAddress,
				TargetNQN:         nvmeof.NQN(targetID),
				TargetPassword:    targetPassword,
				InitiatorNQN:      nvmeof.NQN(clientID),
				InitiatorPassword: consumerPassword,
			})
		case database.VolumeTransportTypeUNSPECIFIED:
			fallthrough
		default:
			err = errors.New("no transport specified on volume")
		}
		if err != nil {
			bestEffortUnauthorize(ctx, producerExecutor, transport.Type, volumedb.ID, targetID, clientID)
			unlockOS()
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to connect volume: %w", err))
		}
	}
	unlockOS()

	// Tx 2: short detached optimistic commit re-verifying clientHost.
	updated, txErr := s.commitVolumeTx(ctx, volumedb.ID, expectedUpdateTime, func(tx *gorm.DB, txCtx context.Context, current *database.Volume) error {
		freshClient, err := s.loadHost(txCtx, tx, req.Msg.ClientHost)
		if err != nil {
			return err
		}
		if freshClient.Role.Data().Type != database.HostRoleTypeClient {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("host must have CLIENT role"))
		}
		if !freshClient.UpdateTime.Equal(expectedClientUpdateTime) {
			return connect.NewError(connect.CodeAborted, errors.New("client host was modified concurrently"))
		}

		currentTransport := current.Transport.Data()
		switch currentTransport.Type {
		case database.VolumeTransportTypeISCSI:
			if currentTransport.ISCSI == nil {
				return connect.NewError(connect.CodeInternal, errors.New("missing iscsi transport details"))
			}
			iscsiCopy := *currentTransport.ISCSI
			iscsiCopy.InitiatorIQN = clientID
			iscsiCopy.InitiatorPassword = consumerPassword
			currentTransport.ISCSI = &iscsiCopy
		case database.VolumeTransportTypeNVMEOF_TCP:
			if currentTransport.NVMEOF == nil {
				return connect.NewError(connect.CodeInternal, errors.New("missing nvmeof transport details"))
			}
			nvmeCopy := *currentTransport.NVMEOF
			nvmeCopy.InitiatorNQN = clientID
			nvmeCopy.InitiatorPassword = consumerPassword
			currentTransport.NVMEOF = &nvmeCopy
		case database.VolumeTransportTypeUNSPECIFIED:
			return connect.NewError(connect.CodeInternal, errors.New("no transport specified for initiator connection"))
		}
		current.Transport = datatypes.NewJSONType(currentTransport)
		current.ClientHost = req.Msg.ClientHost
		current.Status = database.VolumeStatusCONNECTED
		return nil
	})
	if txErr != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedTxTimeout)
		defer cancel()
		if unlockCleanup, lockErr := s.hostCoord.LockHostOS(cleanupCtx, serverHost.Name, clientHost.Name); lockErr == nil {
			var disconnectErr, unauthErr error
			switch transport.Type {
			case database.VolumeTransportTypeISCSI:
				disconnectErr = iscsi.With(consumerExecutor).DisconnectTarget(cleanupCtx, iscsi.DisconnectTargetArguments{
					TargetIQN:     iscsi.IQN(targetID),
					TargetAddress: targetAddress,
				})
				unauthErr = iscsi.With(producerExecutor).Unauthorize(cleanupCtx, iscsi.UnauthorizeArguments{
					TargetIQN:    iscsi.IQN(targetID),
					InitiatorIQN: iscsi.IQN(clientID),
				})
			case database.VolumeTransportTypeNVMEOF_TCP:
				disconnectErr = nvmeof.With(consumerExecutor).DisconnectTarget(cleanupCtx, nvmeof.DisconnectTargetArguments{
					TargetNQN: nvmeof.NQN(targetID),
				})
				unauthErr = nvmeof.With(producerExecutor).Unauthorize(cleanupCtx, nvmeof.UnauthorizeArguments{
					TargetNQN:    nvmeof.NQN(targetID),
					InitiatorNQN: nvmeof.NQN(clientID),
				})
			case database.VolumeTransportTypeUNSPECIFIED:
				// nothing to clean up
			}
			unlockCleanup()
			if disconnectErr != nil {
				slogctx.Warn(cleanupCtx, "failed to disconnect target during connect rollback", "volumeId", volumedb.ID, slogctx.Err(disconnectErr))
			}
			if unauthErr != nil {
				slogctx.Warn(cleanupCtx, "failed to unauthorize client during connect rollback", "volumeId", volumedb.ID, slogctx.Err(unauthErr))
			}
		} else {
			slogctx.Warn(cleanupCtx, "failed to lock host OS during connect rollback", "volumeId", volumedb.ID, slogctx.Err(lockErr))
		}

		if code := connect.CodeOf(txErr); code != connect.CodeUnknown {
			return nil, txErr
		}
		if errors.Is(txErr, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, txErr)
		}
		return nil, connect.NewError(connect.CodeInternal, txErr)
	}

	volumeapi, err := s.converter.FromDBToAPI(updated)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}
	return connect.NewResponse(&zfsilov1.ConnectVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) DisconnectVolume(ctx context.Context, req *connect.Request[zfsilov1.DisconnectVolumeRequest]) (*connect.Response[zfsilov1.DisconnectVolumeResponse], error) {
	unlock, err := s.volumeLocks.lock(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// Phase 1: read-only lookup and state checks.
	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	switch {
	case !volumedb.IsPublished():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not published"))
	case volumedb.IsMounted():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is mounted"))
	case volumedb.IsStaged():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is staged"))
	case !volumedb.IsConnected():
		volumeapi, err := s.converter.FromDBToAPI(volumedb)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
		}
		return connect.NewResponse(&zfsilov1.DisconnectVolumeResponse{Volume: volumeapi}), nil
	}

	expectedUpdateTime := volumedb.UpdateTime

	producerExecutor, serverHost, err := s.getExecutorForHost(ctx, s.database, volumedb.ServerHost)
	if err != nil {
		return nil, err
	}
	consumerExecutor, clientHost, err := s.getExecutorForHost(ctx, s.database, volumedb.ClientHost)
	if err != nil {
		return nil, err
	}

	transport := volumedb.Transport.Data()
	targetID, targetAddress, _, err := extractTargetDetails(transport)
	if err != nil {
		return nil, err
	}

	clientID := extractInitiatorID(transport)
	if clientID == "" {
		clientID, err = getClientID(clientHost, transport)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get client ID for volume disconnection: %w", err))
		}
	}

	// OS execution outside any SQLite transaction under sorted host OS locks.
	unlockOS, err := s.hostCoord.LockHostOS(ctx, serverHost.Name, clientHost.Name)
	if err != nil {
		return nil, err
	}
	isConnected, probeErr := checkTargetConnected(ctx, consumerExecutor, transport.Type, targetID)
	if probeErr != nil {
		unlockOS()
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check target connection for volume disconnection: %w", probeErr))
	}
	if isConnected {
		switch transport.Type {
		case database.VolumeTransportTypeISCSI:
			err = iscsi.With(consumerExecutor).DisconnectTarget(ctx, iscsi.DisconnectTargetArguments{
				TargetIQN:     iscsi.IQN(targetID),
				TargetAddress: targetAddress,
			})
		case database.VolumeTransportTypeNVMEOF_TCP:
			err = nvmeof.With(consumerExecutor).DisconnectTarget(ctx, nvmeof.DisconnectTargetArguments{
				TargetNQN: nvmeof.NQN(targetID),
			})
		case database.VolumeTransportTypeUNSPECIFIED:
			fallthrough
		default:
			err = errors.New("no transport specified for volume disconnection")
		}
		if err != nil {
			unlockOS()
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to disconnect volume: %w", err))
		}
	}

	isAuthorized, probeErr := checkClientAuthorized(ctx, producerExecutor, transport.Type, targetID, clientID)
	if probeErr != nil {
		unlockOS()
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check client authorization for volume disconnection: %w", probeErr))
	}
	if isAuthorized {
		switch transport.Type {
		case database.VolumeTransportTypeISCSI:
			err = iscsi.With(producerExecutor).Unauthorize(ctx, iscsi.UnauthorizeArguments{
				TargetIQN:    iscsi.IQN(targetID),
				InitiatorIQN: iscsi.IQN(clientID),
			})
		case database.VolumeTransportTypeNVMEOF_TCP:
			err = nvmeof.With(producerExecutor).Unauthorize(ctx, nvmeof.UnauthorizeArguments{
				TargetNQN:    nvmeof.NQN(targetID),
				InitiatorNQN: nvmeof.NQN(clientID),
			})
		case database.VolumeTransportTypeUNSPECIFIED:
			fallthrough
		default:
			err = errors.New("no transport specified for volume disconnection")
		}
		if err != nil {
			unlockOS()
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to unauthorize client: %w", err))
		}
	}
	unlockOS()

	// Tx 2: short detached optimistic commit cloning nested transport struct.
	updated, err := s.commitVolumeTx(ctx, volumedb.ID, expectedUpdateTime, func(_ *gorm.DB, _ context.Context, current *database.Volume) error {
		currentTransport := current.Transport.Data()
		switch currentTransport.Type {
		case database.VolumeTransportTypeISCSI:
			if currentTransport.ISCSI == nil {
				return connect.NewError(connect.CodeInternal, errors.New("missing iscsi transport details for volume disconnection"))
			}
			iscsiCopy := *currentTransport.ISCSI
			iscsiCopy.InitiatorIQN = ""
			iscsiCopy.InitiatorPassword = ""
			currentTransport.ISCSI = &iscsiCopy
		case database.VolumeTransportTypeNVMEOF_TCP:
			if currentTransport.NVMEOF == nil {
				return connect.NewError(connect.CodeInternal, errors.New("missing nvmeof transport details for volume disconnection"))
			}
			nvmeCopy := *currentTransport.NVMEOF
			nvmeCopy.InitiatorNQN = ""
			nvmeCopy.InitiatorPassword = ""
			currentTransport.NVMEOF = &nvmeCopy
		case database.VolumeTransportTypeUNSPECIFIED:
			return connect.NewError(connect.CodeInternal, errors.New("no transport specified for volume disconnection"))
		}
		current.Transport = datatypes.NewJSONType(currentTransport)
		current.ClientHost = ""
		current.Status = database.VolumeStatusPUBLISHED
		return nil
	})
	if err != nil {
		if code := connect.CodeOf(err); code != connect.CodeUnknown {
			return nil, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	volumeapi, err := s.converter.FromDBToAPI(updated)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}
	return connect.NewResponse(&zfsilov1.DisconnectVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) StageVolume(ctx context.Context, req *connect.Request[zfsilov1.StageVolumeRequest]) (*connect.Response[zfsilov1.StageVolumeResponse], error) {
	unlock, err := s.volumeLocks.lock(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	stagingPath := cleanPath(req.Msg.StagingPath)
	if stagingPath == "/" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("staging path must not be root"))
	}

	// Phase 1: read-only lookup and state checks.
	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	switch {
	case !volumedb.IsPublished():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not published"))
	case !volumedb.IsConnected():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not connected"))
	case volumedb.IsStaged():
		if cleanPath(volumedb.StagingPath) == stagingPath {
			volumeapi, err := s.converter.FromDBToAPI(volumedb)
			if err != nil {
				return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
			}
			return connect.NewResponse(&zfsilov1.StageVolumeResponse{Volume: volumeapi}), nil
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("volume is already staged at %s", volumedb.StagingPath))
	}

	expectedUpdateTime := volumedb.UpdateTime

	consumerExecutor, _, err := s.getExecutorForHost(ctx, s.database, volumedb.ClientHost)
	if err != nil {
		return nil, err
	}

	transport := volumedb.Transport.Data()
	targetID, targetAddress, _, err := extractTargetDetails(transport)
	if err != nil {
		return nil, err
	}

	devicePattern, err := volumedb.DevicePathClient(targetAddress, targetID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get device path pattern: %w", err))
	}

	// OS execution outside any SQLite transaction (and never holding LockHostOS).
	isMounted, err := mount.With(consumerExecutor).IsMounted(ctx, stagingPath)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check staging path mount: %w", err))
	}
	if !isMounted {
		// Wait for block device to appear on the client side.
		devicePath, err := fs.With(consumerExecutor).WaitForDevice(ctx, fs.WaitForDeviceArguments{
			Device:  devicePattern,
			Timeout: 30 * time.Second,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to wait for block device %s: %w", devicePattern, err))
		}

		if volumedb.Mode == database.VolumeModeFILESYSTEM {
			// Check if filesystem exists.
			fsType, err := fs.With(consumerExecutor).GetFSType(ctx, devicePath)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get filesystem type: %w", err))
			}

			if fsType == "" {
				// Format the device.
				err = fs.With(consumerExecutor).Format(ctx, fs.FormatArguments{
					Device:        devicePath,
					WaitForDevice: false,
				})
				if err != nil {
					return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to format device: %w", err))
				}
			}
		}

		// Create staging path.
		_, err = literal.With(consumerExecutor).Run(ctx, fmt.Sprintf("mkdir -m 0750 -p %s", stagingPath))
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to create staging path: %w", err))
		}

		// Mount volume to staging path.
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

		err = mount.With(consumerExecutor).Mount(ctx, mountArgs)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to mount volume to staging path: %w", err))
		}
	}

	// Tx 2: short detached optimistic commit.
	updated, err := s.commitVolumeTx(ctx, volumedb.ID, expectedUpdateTime, func(_ *gorm.DB, _ context.Context, current *database.Volume) error {
		current.StagingPath = stagingPath
		current.Status = database.VolumeStatusSTAGED
		return nil
	})
	if err != nil {
		if code := connect.CodeOf(err); code != connect.CodeUnknown {
			return nil, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	volumeapi, err := s.converter.FromDBToAPI(updated)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}
	return connect.NewResponse(&zfsilov1.StageVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) UnstageVolume(ctx context.Context, req *connect.Request[zfsilov1.UnstageVolumeRequest]) (*connect.Response[zfsilov1.UnstageVolumeResponse], error) {
	unlock, err := s.volumeLocks.lock(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// Phase 1: read-only lookup and state checks.
	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	switch {
	case !volumedb.IsConnected():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not connected"))
	case volumedb.IsMounted():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is still mounted to one or more target paths"))
	case !volumedb.IsStaged():
		volumeapi, err := s.converter.FromDBToAPI(volumedb)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
		}
		return connect.NewResponse(&zfsilov1.UnstageVolumeResponse{Volume: volumeapi}), nil
	}

	expectedUpdateTime := volumedb.UpdateTime
	previousStagingPath := cleanPath(volumedb.StagingPath)

	consumerExecutor, _, err := s.getExecutorForHost(ctx, s.database, volumedb.ClientHost)
	if err != nil {
		return nil, err
	}

	// OS execution outside any SQLite transaction.
	isMounted, err := mount.With(consumerExecutor).IsMounted(ctx, previousStagingPath)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check staging path mount: %w", err))
	}
	if isMounted {
		err = mount.With(consumerExecutor).Umount(ctx, mount.UmountArguments{
			Path: previousStagingPath,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to umount volume from staging path: %w", err))
		}
	}

	// Tx 2: short detached optimistic commit.
	updated, err := s.commitVolumeTx(ctx, volumedb.ID, expectedUpdateTime, func(_ *gorm.DB, _ context.Context, current *database.Volume) error {
		current.StagingPath = ""
		current.Status = database.VolumeStatusCONNECTED
		return nil
	})
	if err != nil {
		if code := connect.CodeOf(err); code != connect.CodeUnknown {
			return nil, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to unstage volume: %w", err))
	}

	volumeapi, err := s.converter.FromDBToAPI(updated)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}
	return connect.NewResponse(&zfsilov1.UnstageVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) MountVolume(ctx context.Context, req *connect.Request[zfsilov1.MountVolumeRequest]) (*connect.Response[zfsilov1.MountVolumeResponse], error) {
	unlock, err := s.volumeLocks.lock(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	mountPath := cleanPath(req.Msg.MountPath)
	if mountPath == "/" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("mount path must not be root"))
	}

	// Phase 1: read-only lookup and state checks.
	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	switch {
	case !volumedb.IsPublished():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not published"))
	case !volumedb.IsConnected():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not connected"))
	case !volumedb.IsStaged():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not staged"))
	}

	stagingPath := cleanPath(volumedb.StagingPath)
	if mountPath == stagingPath {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("mount path must not equal staging path"))
	}

	// Check if already mounted to this path.
	if indexOfClean(volumedb.TargetPaths, mountPath) != -1 {
		volumeapi, err := s.converter.FromDBToAPI(volumedb)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
		}
		return connect.NewResponse(&zfsilov1.MountVolumeResponse{Volume: volumeapi}), nil
	}

	expectedUpdateTime := volumedb.UpdateTime

	consumerExecutor, _, err := s.getExecutorForHost(ctx, s.database, volumedb.ClientHost)
	if err != nil {
		return nil, err
	}

	// OS execution outside any SQLite transaction.
	isMounted, err := mount.With(consumerExecutor).IsMounted(ctx, mountPath)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check mount path: %w", err))
	}
	if !isMounted {
		// Create mount path.
		if volumedb.Mode == database.VolumeModeBLOCK {
			_, err = literal.With(consumerExecutor).Run(ctx, fmt.Sprintf("install -m 0644 /dev/null %s", mountPath))
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to touch mount path: %w", err))
			}
		} else {
			_, err = literal.With(consumerExecutor).Run(ctx, fmt.Sprintf("mkdir -m 0750 -p %s", mountPath))
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to touch mount path: %w", err))
			}
		}

		// Perform bind mount from staging path to mount path.
		err = mount.With(consumerExecutor).Mount(ctx, mount.MountArguments{
			SourcePath: stagingPath,
			TargetPath: mountPath,
			Options:    []string{"bind"},
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to bind mount volume: %w", err))
		}
	}

	if volumedb.Mode == database.VolumeModeFILESYSTEM {
		// TODO: I should properly expose the volume to non-root users.
		_, err = literal.With(consumerExecutor).Run(ctx, fmt.Sprintf("chmod 0777 %s", mountPath))
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to chmod mount path: %w", err))
		}
	}

	// Tx 2: short detached optimistic commit.
	updated, err := s.commitVolumeTx(ctx, volumedb.ID, expectedUpdateTime, func(_ *gorm.DB, _ context.Context, current *database.Volume) error {
		if indexOfClean(current.TargetPaths, mountPath) == -1 {
			current.TargetPaths = append(current.TargetPaths, mountPath)
		}
		current.Status = database.VolumeStatusMOUNTED
		return nil
	})
	if err != nil {
		code := connect.CodeOf(err)
		if code != connect.CodeUnknown {
			return nil, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	volumeapi, err := s.converter.FromDBToAPI(updated)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}
	return connect.NewResponse(&zfsilov1.MountVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) UnmountVolume(ctx context.Context, req *connect.Request[zfsilov1.UnmountVolumeRequest]) (*connect.Response[zfsilov1.UnmountVolumeResponse], error) {
	unlock, err := s.volumeLocks.lock(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	mountPath := cleanPath(req.Msg.MountPath)
	if mountPath == "/" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("mount path must not be root"))
	}

	// Phase 1: read-only lookup and idempotency check.
	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	if indexOfClean(volumedb.TargetPaths, mountPath) == -1 {
		// Already unmounted from this path or never mounted.
		volumeapi, err := s.converter.FromDBToAPI(volumedb)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
		}
		return connect.NewResponse(&zfsilov1.UnmountVolumeResponse{Volume: volumeapi}), nil
	}

	expectedUpdateTime := volumedb.UpdateTime

	consumerExecutor, _, err := s.getExecutorForHost(ctx, s.database, volumedb.ClientHost)
	if err != nil {
		return nil, err
	}

	// OS execution outside any SQLite transaction.
	isMounted, err := mount.With(consumerExecutor).IsMounted(ctx, mountPath)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to check mount path: %w", err))
	}
	if isMounted {
		err = mount.With(consumerExecutor).Umount(ctx, mount.UmountArguments{
			Path: mountPath,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to umount volume: %w", err))
		}
	}

	// Tx 2: short detached optimistic commit.
	updated, err := s.commitVolumeTx(ctx, volumedb.ID, expectedUpdateTime, func(_ *gorm.DB, _ context.Context, current *database.Volume) error {
		idx := indexOfClean(current.TargetPaths, mountPath)
		if idx != -1 {
			current.TargetPaths = append(current.TargetPaths[:idx], current.TargetPaths[idx+1:]...)
		}
		if len(current.TargetPaths) == 0 {
			current.TargetPaths = datatypes.JSONSlice[string]{}
			current.Status = database.VolumeStatusSTAGED
		}
		return nil
	})
	if err != nil {
		if code := connect.CodeOf(err); code != connect.CodeUnknown {
			return nil, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to unmount volume: %w", err))
	}

	volumeapi, err := s.converter.FromDBToAPI(updated)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to map volume: %w", err))
	}
	return connect.NewResponse(&zfsilov1.UnmountVolumeResponse{Volume: volumeapi}), nil
}

func (s *VolumeService) StatsVolume(ctx context.Context, req *connect.Request[zfsilov1.StatsVolumeRequest]) (*connect.Response[zfsilov1.StatsVolumeResponse], error) {
	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	switch {
	case !volumedb.IsPublished():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not published"))
	case !volumedb.IsConnected():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not connected"))
	case !volumedb.IsStaged():
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is not staged"))
	}

	producerExecutor, _, err := s.getExecutorForHost(ctx, s.database, volumedb.ServerHost)
	if err != nil {
		return nil, err
	}

	consumerExecutor, _, err := s.getExecutorForHost(ctx, s.database, volumedb.ClientHost)
	if err != nil {
		return nil, err
	}

	var usage []*zfsilov1.StatsVolumeResponse_Stats_Usage
	switch volumedb.Mode {
	case database.VolumeModeBLOCK:
		var values []int64
		for _, prop := range []string{"used", "usedds"} {
			valueString, err := zfs.With(producerExecutor).GetProperty(ctx, zfs.GetPropertyArguments{
				Name:        volumedb.DatasetID,
				PropertyKey: prop,
			})
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get stats property %s: %w", prop, err))
			}

			value, err := strconv.ParseInt(valueString, 10, 64)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to parse property %s: %w", prop, err))
			}
			values = append(values, value)
		}
		usage = append(usage, &zfsilov1.StatsVolumeResponse_Stats_Usage{
			Total:     values[0],
			Used:      values[1],
			Available: values[0] - values[1],
			Unit:      zfsilov1.StatsVolumeResponse_Stats_Usage_UNIT_BYTES,
		})
	case database.VolumeModeFILESYSTEM:
		// Use staging path for stats.
		statsPath := volumedb.StagingPath

		valueString, err := literal.With(consumerExecutor).Run(ctx, fmt.Sprintf(
			"df -BK '%s' --output=size,used,avail,itotal,iused,iavail | sed 1d",
			statsPath,
		))
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get stats: %w", err))
		}

		valueParts := strings.Fields(valueString)

		totalBytes, err := strconv.ParseInt(strings.TrimSuffix(valueParts[0], "K"), 10, 64)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to parse part[0]=%s: %w", valueParts[0], err))
		}
		totalBytes *= 1024
		usedBytes, err := strconv.ParseInt(strings.TrimSuffix(valueParts[1], "K"), 10, 64)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to parse part[1]=%s: %w", valueParts[1], err))
		}
		usedBytes *= 1024
		availableBytes, err := strconv.ParseInt(strings.TrimSuffix(valueParts[2], "K"), 10, 64)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to parse part[2]=%s: %w", valueParts[2], err))
		}
		availableBytes *= 1024
		totalInodes, err := strconv.ParseInt(valueParts[3], 10, 64)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to parse part[3]=%s: %w", valueParts[3], err))
		}
		usedInodes, err := strconv.ParseInt(valueParts[4], 10, 64)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to parse part[4]=%s: %w", valueParts[4], err))
		}
		availableInodes, err := strconv.ParseInt(valueParts[5], 10, 64)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to parse part[5]=%s: %w", valueParts[5], err))
		}

		usage = append(
			usage,
			&zfsilov1.StatsVolumeResponse_Stats_Usage{
				Total:     totalBytes,
				Used:      usedBytes,
				Available: availableBytes,
				Unit:      zfsilov1.StatsVolumeResponse_Stats_Usage_UNIT_BYTES,
			},
			&zfsilov1.StatsVolumeResponse_Stats_Usage{
				Total:     totalInodes,
				Used:      usedInodes,
				Available: availableInodes,
				Unit:      zfsilov1.StatsVolumeResponse_Stats_Usage_UNIT_INODES,
			},
		)
	case database.VolumeModeUNSPECIFIED:
		fallthrough
	default:
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("unsupported volume mode: %s", volumedb.Mode))
	}

	return connect.NewResponse(&zfsilov1.StatsVolumeResponse{Stats: &zfsilov1.StatsVolumeResponse_Stats{
		Usage: usage,
	}}), nil
}

func (s *VolumeService) SyncVolume(ctx context.Context, req *connect.Request[zfsilov1.SyncVolumeRequest]) (*connect.Response[zfsilov1.SyncVolumeResponse], error) {
	unlock, err := s.volumeLocks.lock(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	volumedb, err := gorm.G[*database.Volume](s.database).Where("id = ?", req.Msg.Id).First(ctx)
	switch {
	case err == nil:
		// okay
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, connect.NewError(connect.CodeNotFound, errors.New("volume does not exist"))
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nil, contextToConnectError(err)
	default:
		return nil, connect.NewError(connect.CodeUnknown, fmt.Errorf("failed to get volume: %w", err))
	}

	if err = s.syncer.Sync(ctx, volumedb); err != nil {
		if code := connect.CodeOf(err); code == connect.CodeCanceled || code == connect.CodeDeadlineExceeded {
			return nil, err
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, contextToConnectError(err)
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to sync volume: %w", err))
	}
	return connect.NewResponse(&zfsilov1.SyncVolumeResponse{}), nil
}

func (s *VolumeService) SyncVolumes(ctx context.Context, _ *connect.Request[zfsilov1.SyncVolumesRequest]) (*connect.Response[zfsilov1.SyncVolumesResponse], error) {
	volumes, err := gorm.G[*database.Volume](s.database).Select("id").Find(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, contextToConnectError(err)
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to list volumes for sync: %w", err))
	}
	if len(volumes) == 0 {
		return connect.NewResponse(&zfsilov1.SyncVolumesResponse{}), nil
	}

	jobs := make(chan string, len(volumes))
	for _, v := range volumes {
		jobs <- v.ID
	}
	close(jobs)

	workerCount := min(syncVolumesWorkerCount, len(volumes))
	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		syncErrors []string
	)
	for range workerCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for volumeID := range jobs {
				if ctx.Err() != nil {
					return
				}

				unlock, lockErr := s.volumeLocks.lock(ctx, volumeID)
				if lockErr != nil {
					if ctx.Err() != nil {
						return
					}
					mu.Lock()
					syncErrors = append(syncErrors, fmt.Sprintf("volume %s: %s", volumeID, lockErr))
					mu.Unlock()
					continue
				}

				volumedb, getErr := gorm.G[*database.Volume](s.database).Where("id = ?", volumeID).First(ctx)
				if getErr != nil {
					unlock()
					if errors.Is(getErr, gorm.ErrRecordNotFound) {
						continue
					}
					if ctx.Err() != nil {
						return
					}
					mu.Lock()
					syncErrors = append(syncErrors, fmt.Sprintf("volume %s: %s", volumeID, getErr))
					mu.Unlock()
					continue
				}

				syncErr := s.syncer.Sync(ctx, volumedb)
				unlock()
				if syncErr != nil {
					if ctx.Err() != nil ||
						errors.Is(syncErr, context.Canceled) ||
						errors.Is(syncErr, context.DeadlineExceeded) ||
						connect.CodeOf(syncErr) == connect.CodeCanceled ||
						connect.CodeOf(syncErr) == connect.CodeDeadlineExceeded {
						return
					}
					mu.Lock()
					syncErrors = append(syncErrors, fmt.Sprintf("volume %s: %s", volumeID, syncErr))
					mu.Unlock()
				}
			}
		}()
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-ctx.Done():
		return nil, contextToConnectError(ctx.Err())
	case <-done:
	}
	if err := ctx.Err(); err != nil {
		return nil, contextToConnectError(err)
	}

	if len(syncErrors) > 0 {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to sync volumes: %s", strings.Join(syncErrors, "; ")))
	}
	return connect.NewResponse(&zfsilov1.SyncVolumesResponse{}), nil
}

func (s *VolumeService) commitVolumeTx(
	ctx context.Context,
	volumeID string,
	expectedUpdateTime time.Time,
	mutate func(tx *gorm.DB, txCtx context.Context, current *database.Volume) error,
) (*database.Volume, error) {
	txCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedTxTimeout)
	defer cancel()

	var updated *database.Volume
	err := s.database.WithContext(txCtx).Transaction(func(tx *gorm.DB) error {
		current, err := gorm.G[*database.Volume](tx).Where("id = ?", volumeID).First(txCtx)
		if err != nil {
			return err
		}
		if !current.UpdateTime.Equal(expectedUpdateTime) {
			return connect.NewError(connect.CodeAborted, errors.New("volume was modified concurrently"))
		}
		if err := mutate(tx, txCtx, current); err != nil {
			return err
		}
		rows, err := gorm.G[*database.Volume](tx).Select("*").Omit("create_time").Updates(txCtx, current) //nolint:unqueryvet // GORM Select("*") includes zero-value fields in UPDATE.
		if err != nil {
			return fmt.Errorf("failed to update volume in database: %w", err)
		}
		if rows == 0 {
			return gorm.ErrRecordNotFound
		}
		updated = current
		return nil
	})
	return updated, err
}

func (s *VolumeService) loadHost(ctx context.Context, db *gorm.DB, hostID string) (*database.Host, error) {
	if hostID == "" {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("host ID is empty"))
	}
	// We search by name.
	host, err := gorm.G[*database.Host](db).Where("name = ?", hostID).First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("host %s not found", hostID))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get host %s: %w", hostID, err))
	}
	return host, nil
}

func (s *VolumeService) getExecutorForHost(ctx context.Context, db *gorm.DB, hostID string) (libcommand.Executor, *database.Host, error) {
	host, err := s.loadHost(ctx, db, hostID)
	if err != nil {
		return nil, nil, err
	}
	executor, err := s.executorFactory.BuildExecutor(host)
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to build executor for host %s: %w", hostID, err))
	}
	return executor, host, nil
}
