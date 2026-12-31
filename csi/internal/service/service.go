// Package service defines the application services.
package service

import (
	"context"
	"crypto/tls"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"github.com/container-storage-interface/spec/lib/go/csi"
	zfsilov1 "github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1"
	"github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1/zfsilov1connect"
	"github.com/jovulic/zfsilo/csi/internal/extvar"
	"github.com/jovulic/zfsilo/lib/structutil"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

type ParameterOption struct {
	Key   string
	Value string
}

type Parameters map[string]string

func (dict Parameters) ParentDatasetID() string {
	return dict["parent_dataset_id"]
}

func (dict Parameters) Options() []ParameterOption {
	// NOTE: Options are defined as parameters that have an o_ prefix.
	var options []ParameterOption
	for key, value := range dict {
		if key, ok := strings.CutPrefix(key, "o_"); ok {
			option := ParameterOption{
				Key:   key,
				Value: value,
			}
			options = append(options, option)
		}
	}
	return options
}

func (dict Parameters) Sparse() bool {
	value := dict["sparse"]
	return value == "true"
}

func (dict Parameters) Transport() (zfsilov1.Volume_Transport, error) {
	val := dict["transport"]
	switch strings.ToLower(val) {
	case "nvmeof", "nvmeof_tcp":
		return zfsilov1.Volume_TRANSPORT_NVMEOF_TCP, nil
	case "", "iscsi":
		return zfsilov1.Volume_TRANSPORT_ISCSI, nil
	default:
		return zfsilov1.Volume_TRANSPORT_ISCSI, status.Errorf(codes.InvalidArgument, "unsupported volume transport: %s", val)
	}
}

type CSIServiceConfig struct {
	Secret        string `validate:"required"`
	ZFSiloAddress string `validate:"required"`
	HostID        string `validate:"required"`
}

// CSIService implements the CSI specification.
//
// specification: https://github.com/container-storage-interface/spec/blob/master/spec.md
type CSIService struct {
	csi.UnimplementedIdentityServer
	csi.UnimplementedControllerServer
	csi.UnimplementedNodeServer

	secret        string
	zfsiloAddress string
	hostID        string

	lock          sync.Mutex
	started       bool
	volumeClient  zfsilov1connect.VolumeServiceClient
	hostClient    zfsilov1connect.HostServiceClient
	serviceClient zfsilov1connect.ServiceClient
}

func NewCSIService(config CSIServiceConfig) *CSIService {
	if err := structutil.Apply(&config); err != nil {
		message := fmt.Sprintf("command: failed to process config: %s", err)
		panic(message)
	}
	return &CSIService{
		secret:        config.Secret,
		zfsiloAddress: config.ZFSiloAddress,
		hostID:        config.HostID,
	}
}

func (s *CSIService) Start(ctx context.Context) error {
	s.lock.Lock()
	defer s.lock.Unlock()

	if s.started {
		return nil
	}

	httpClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	s.volumeClient = zfsilov1connect.NewVolumeServiceClient(
		httpClient,
		s.zfsiloAddress,
		connect.WithInterceptors(s.authInterceptor()),
	)
	s.hostClient = zfsilov1connect.NewHostServiceClient(
		httpClient,
		s.zfsiloAddress,
		connect.WithInterceptors(s.authInterceptor()),
	)
	s.serviceClient = zfsilov1connect.NewServiceClient(
		httpClient,
		s.zfsiloAddress,
		connect.WithInterceptors(s.authInterceptor()),
	)

	s.started = true
	return nil
}

func (s *CSIService) Stop(ctx context.Context) error {
	s.lock.Lock()
	defer s.lock.Unlock()

	if !s.started {
		return nil
	}

	s.volumeClient = nil
	s.hostClient = nil
	s.serviceClient = nil

	s.started = false
	return nil
}

func (s *CSIService) GetPluginInfo(context.Context, *csi.GetPluginInfoRequest) (*csi.GetPluginInfoResponse, error) {
	return &csi.GetPluginInfoResponse{
		Name:          "zfsilo-csi",
		VendorVersion: extvar.Version,
		Manifest:      nil,
	}, nil
}

func (s *CSIService) GetPluginCapabilities(context.Context, *csi.GetPluginCapabilitiesRequest) (*csi.GetPluginCapabilitiesResponse, error) {
	return &csi.GetPluginCapabilitiesResponse{
		Capabilities: []*csi.PluginCapability{
			{
				Type: &csi.PluginCapability_Service_{
					Service: &csi.PluginCapability_Service{
						Type: csi.PluginCapability_Service_CONTROLLER_SERVICE,
					},
				},
			},
			{
				Type: &csi.PluginCapability_VolumeExpansion_{
					VolumeExpansion: &csi.PluginCapability_VolumeExpansion{
						Type: csi.PluginCapability_VolumeExpansion_ONLINE,
					},
				},
			},
		},
	}, nil
}

func (s *CSIService) Probe(context.Context, *csi.ProbeRequest) (*csi.ProbeResponse, error) {
	return &csi.ProbeResponse{
		Ready: &wrapperspb.BoolValue{Value: true},
	}, nil
}

func (s *CSIService) CreateVolume(ctx context.Context, req *csi.CreateVolumeRequest) (*csi.CreateVolumeResponse, error) {
	if err := validateCreateVolumeRequest(req); err != nil {
		return nil, err
	}

	params := make(Parameters)
	maps.Copy(params, req.GetParameters())
	maps.Copy(params, req.GetMutableParameters())

	name := req.GetName()
	id := toVolumeID(name)
	datasetID := toDatasetID(name, params.ParentDatasetID())

	// Determine mode. Default to filesystem if not specified.
	mode := zfsilov1.Volume_MODE_FILESYSTEM
	for _, cap := range req.GetVolumeCapabilities() {
		if cap.GetBlock() != nil {
			mode = zfsilov1.Volume_MODE_BLOCK
			break
		}
	}

	// Determine capacity. Defaults to 1GB.
	capacityBytes := req.GetCapacityRange().GetRequiredBytes()
	if capacityBytes == 0 {
		capacityBytes = 1 * 1024 * 1024 * 1024
	}

	options := params.Options()
	zfsOptions := make([]*zfsilov1.Volume_Option, 0, len(options))
	for _, opt := range options {
		zfsOptions = append(zfsOptions, &zfsilov1.Volume_Option{
			Key:   opt.Key,
			Value: opt.Value,
		})
	}

	transport, err := params.Transport()
	if err != nil {
		return nil, err
	}

	volContext := make(map[string]string)
	if storageHost := params["storage_host"]; storageHost != "" {
		volContext["storage_host"] = storageHost
	}
	switch transport {
	case zfsilov1.Volume_TRANSPORT_NVMEOF_TCP:
		volContext["transport"] = "nvmeof_tcp"
	case zfsilov1.Volume_TRANSPORT_ISCSI:
		volContext["transport"] = "iscsi"
	case zfsilov1.Volume_TRANSPORT_UNSPECIFIED:
		// Leave unset.
	}

	resp, err := s.volumeClient.CreateVolume(ctx, connect.NewRequest(&zfsilov1.CreateVolumeRequest{
		Volume: &zfsilov1.Volume{
			Id:            id,
			Name:          toVolumeName(name),
			DatasetId:     datasetID,
			Mode:          mode,
			CapacityBytes: capacityBytes,
			Sparse:        proto.Bool(params.Sparse()),
			Options:       zfsOptions,
			Transport:     transport.Enum(),
		},
	}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeAlreadyExists {
			// Check if the volume already exists and is compatible.
			getResp, getErr := s.volumeClient.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: id}))
			if getErr != nil {
				// Return original "already exists" error if GetVolume fails.
				return nil, mapError(err)
			}

			vol := getResp.Msg.Volume
			if vol.CapacityBytes == capacityBytes && vol.DatasetId == datasetID {
				return &csi.CreateVolumeResponse{
					Volume: &csi.Volume{
						VolumeId:      id,
						CapacityBytes: vol.CapacityBytes,
						VolumeContext: volContext,
					},
				}, nil
			}
			return nil, status.Error(codes.AlreadyExists, "volume already exists with different parameters")
		}
		return nil, mapError(err)
	}

	return &csi.CreateVolumeResponse{
		Volume: &csi.Volume{
			VolumeId:      id,
			CapacityBytes: resp.Msg.Volume.CapacityBytes,
			VolumeContext: volContext,
		},
	}, nil
}

func (s *CSIService) DeleteVolume(ctx context.Context, req *csi.DeleteVolumeRequest) (*csi.DeleteVolumeResponse, error) {
	if err := validateDeleteVolumeRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()

	_, err := s.volumeClient.DeleteVolume(ctx, connect.NewRequest(&zfsilov1.DeleteVolumeRequest{
		Id: id,
	}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound || isErrorID(err) {
			return &csi.DeleteVolumeResponse{}, nil
		}
		return nil, mapError(err)
	}

	return &csi.DeleteVolumeResponse{}, nil
}

func (s *CSIService) ControllerPublishVolume(ctx context.Context, req *csi.ControllerPublishVolumeRequest) (*csi.ControllerPublishVolumeResponse, error) {
	if err := validateControllerPublishVolumeRequest(req); err != nil {
		return nil, err
	}

	nodeID := req.GetNodeId()
	id := req.GetVolumeId()

	// Get volume to determine transport.
	getResp, err := s.volumeClient.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: id}))
	if err != nil {
		return nil, mapErrorID(err)
	}
	vol := getResp.Msg.Volume

	transport := zfsilov1.Volume_TRANSPORT_ISCSI
	if vol.Transport != nil && *vol.Transport != zfsilov1.Volume_TRANSPORT_UNSPECIFIED {
		transport = *vol.Transport
	} else if rawTransport := req.GetVolumeContext()["transport"]; rawTransport != "" {
		parsed, parseErr := Parameters{"transport": rawTransport}.Transport()
		if parseErr != nil {
			return nil, parseErr
		}
		transport = parsed
	}

	// Verify node exists before publishing (preserves C-03 when storage_host is omitted).
	hostID, ok := strings.CutPrefix(nodeID, "hosts/")
	if !ok || hostID == "" {
		return nil, status.Errorf(codes.NotFound, "node %s not found", nodeID)
	}
	if _, err := s.hostClient.GetHost(ctx, connect.NewRequest(&zfsilov1.GetHostRequest{Id: hostID})); err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound || isErrorID(err) {
			return nil, status.Errorf(codes.NotFound, "node %s not found", nodeID)
		}
		return nil, mapError(err)
	}

	serverHost := req.GetVolumeContext()["storage_host"]
	if serverHost == "" && vol.ServerHost != nil {
		serverHost = *vol.ServerHost
	}

	// Publish (make target available).
	_, err = s.volumeClient.PublishVolume(ctx, connect.NewRequest(&zfsilov1.PublishVolumeRequest{
		Id:         id,
		Transport:  transport,
		ServerHost: serverHost,
	}))
	if err != nil {
		return nil, mapError(err)
	}

	// Connect (associate with node and login).
	connectResp, err := s.volumeClient.ConnectVolume(ctx, connect.NewRequest(&zfsilov1.ConnectVolumeRequest{
		Id:         id,
		ClientHost: nodeID,
	}))
	if err != nil {
		return nil, mapError(err)
	}

	// Verify it's connected to the right node ID.
	actualClientHost := connectResp.Msg.Volume.ClientHost
	if actualClientHost != nil && *actualClientHost != "" && *actualClientHost != nodeID {
		return nil, status.Errorf(codes.FailedPrecondition, "volume %s is already connected to another node: %s", id, *actualClientHost)
	}

	return &csi.ControllerPublishVolumeResponse{}, nil
}

func (s *CSIService) ControllerUnpublishVolume(ctx context.Context, req *csi.ControllerUnpublishVolumeRequest) (*csi.ControllerUnpublishVolumeResponse, error) {
	if err := validateControllerUnpublishVolumeRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()
	nodeID := req.GetNodeId()

	// Get volume status.
	getResp, err := s.volumeClient.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: id}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound || isErrorID(err) {
			return &csi.ControllerUnpublishVolumeResponse{}, nil
		}
		return nil, mapError(err)
	}

	vol := getResp.Msg.Volume

	// Check node id. If it is published to a different node, it's already
	// "unpublished".
	connectHost := vol.ClientHost
	if nodeID != "" && connectHost != nil && *connectHost != "" {
		if *connectHost != nodeID {
			return &csi.ControllerUnpublishVolumeResponse{}, nil
		}
	}

	// Disconnect if connected.
	if vol.Status >= zfsilov1.Volume_STATUS_CONNECTED {
		_, err := s.volumeClient.DisconnectVolume(ctx, connect.NewRequest(&zfsilov1.DisconnectVolumeRequest{Id: id}))
		if err != nil {
			return nil, mapError(err)
		}
	}

	// Unpublish if published.
	if vol.Status >= zfsilov1.Volume_STATUS_PUBLISHED {
		_, err := s.volumeClient.UnpublishVolume(ctx, connect.NewRequest(&zfsilov1.UnpublishVolumeRequest{Id: id}))
		if err != nil {
			return nil, mapError(err)
		}
	}

	return &csi.ControllerUnpublishVolumeResponse{}, nil
}

func (s *CSIService) ValidateVolumeCapabilities(ctx context.Context, req *csi.ValidateVolumeCapabilitiesRequest) (*csi.ValidateVolumeCapabilitiesResponse, error) {
	if err := validateValidateVolumeCapabilitiesRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()

	// Fetch volume metadata.
	resp, err := s.volumeClient.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: id}))
	if err != nil {
		return nil, mapErrorID(err)
	}

	vol := resp.Msg.Volume

	// Compare requested capabilities against actual volume capabilities.
	for _, cap := range req.GetVolumeCapabilities() {
		if cap.GetBlock() != nil {
			if vol.Mode != zfsilov1.Volume_MODE_BLOCK {
				return &csi.ValidateVolumeCapabilitiesResponse{
					Message: fmt.Sprintf("volume %s is not in block mode", id),
				}, nil
			}
		}
		if cap.GetMount() != nil {
			if vol.Mode != zfsilov1.Volume_MODE_FILESYSTEM {
				return &csi.ValidateVolumeCapabilitiesResponse{
					Message: fmt.Sprintf("volume %s is not in filesystem mode", id),
				}, nil
			}
		}
	}

	return &csi.ValidateVolumeCapabilitiesResponse{
		Confirmed: &csi.ValidateVolumeCapabilitiesResponse_Confirmed{
			VolumeCapabilities: req.GetVolumeCapabilities(),
		},
	}, nil
}

func (s *CSIService) ListVolumes(ctx context.Context, req *csi.ListVolumesRequest) (*csi.ListVolumesResponse, error) {
	if err := validateListVolumesRequest(req); err != nil {
		return nil, err
	}

	zreq := &zfsilov1.ListVolumesRequest{
		PageSize:  req.GetMaxEntries(),
		PageToken: req.GetStartingToken(),
	}

	resp, err := s.volumeClient.ListVolumes(ctx, connect.NewRequest(zreq))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeInvalidArgument {
			return nil, status.Error(codes.Aborted, err.Error())
		}
		return nil, mapError(err)
	}

	entries := make([]*csi.ListVolumesResponse_Entry, 0, len(resp.Msg.Volumes))
	for _, vol := range resp.Msg.Volumes {
		var publishedNodeIds []string
		if vol.ClientHost != nil && *vol.ClientHost != "" {
			publishedNodeIds = []string{*vol.ClientHost}
		}

		entries = append(entries, &csi.ListVolumesResponse_Entry{
			Volume: &csi.Volume{
				VolumeId:      vol.Id,
				CapacityBytes: vol.CapacityBytes,
			},
			Status: &csi.ListVolumesResponse_VolumeStatus{
				PublishedNodeIds: publishedNodeIds,
			},
		})
	}

	return &csi.ListVolumesResponse{
		Entries:   entries,
		NextToken: resp.Msg.NextPageToken,
	}, nil
}

func (s *CSIService) GetCapacity(ctx context.Context, req *csi.GetCapacityRequest) (*csi.GetCapacityResponse, error) {
	if err := validateGetCapacityRequest(req); err != nil {
		return nil, err
	}

	resp, err := s.serviceClient.GetCapacity(ctx, connect.NewRequest(&zfsilov1.GetCapacityRequest{}))
	if err != nil {
		return nil, mapError(err)
	}

	return &csi.GetCapacityResponse{
		AvailableCapacity: resp.Msg.AvailableCapacityBytes,
	}, nil
}

func (s *CSIService) ControllerGetCapabilities(ctx context.Context, req *csi.ControllerGetCapabilitiesRequest) (*csi.ControllerGetCapabilitiesResponse, error) {
	return &csi.ControllerGetCapabilitiesResponse{
		Capabilities: []*csi.ControllerServiceCapability{
			{
				Type: &csi.ControllerServiceCapability_Rpc{
					Rpc: &csi.ControllerServiceCapability_RPC{
						Type: csi.ControllerServiceCapability_RPC_CREATE_DELETE_VOLUME,
					},
				},
			},
			{
				Type: &csi.ControllerServiceCapability_Rpc{
					Rpc: &csi.ControllerServiceCapability_RPC{
						Type: csi.ControllerServiceCapability_RPC_PUBLISH_UNPUBLISH_VOLUME,
					},
				},
			},
			{
				Type: &csi.ControllerServiceCapability_Rpc{
					Rpc: &csi.ControllerServiceCapability_RPC{
						Type: csi.ControllerServiceCapability_RPC_LIST_VOLUMES,
					},
				},
			},
			{
				Type: &csi.ControllerServiceCapability_Rpc{
					Rpc: &csi.ControllerServiceCapability_RPC{
						Type: csi.ControllerServiceCapability_RPC_GET_CAPACITY,
					},
				},
			},
			{
				Type: &csi.ControllerServiceCapability_Rpc{
					Rpc: &csi.ControllerServiceCapability_RPC{
						Type: csi.ControllerServiceCapability_RPC_EXPAND_VOLUME,
					},
				},
			},
			{
				Type: &csi.ControllerServiceCapability_Rpc{
					Rpc: &csi.ControllerServiceCapability_RPC{
						Type: csi.ControllerServiceCapability_RPC_MODIFY_VOLUME,
					},
				},
			},
		},
	}, nil
}

func (s *CSIService) CreateSnapshot(ctx context.Context, req *csi.CreateSnapshotRequest) (*csi.CreateSnapshotResponse, error) {
	return nil, status.Errorf(codes.InvalidArgument, "method CreateSnapshot not supported")
}

func (s *CSIService) DeleteSnapshot(ctx context.Context, req *csi.DeleteSnapshotRequest) (*csi.DeleteSnapshotResponse, error) {
	return nil, status.Errorf(codes.InvalidArgument, "method DeleteSnapshot not supported")
}

func (s *CSIService) ListSnapshots(ctx context.Context, req *csi.ListSnapshotsRequest) (*csi.ListSnapshotsResponse, error) {
	return nil, status.Errorf(codes.InvalidArgument, "method ListSnapshots not supported")
}

func (s *CSIService) GetSnapshot(ctx context.Context, req *csi.GetSnapshotRequest) (*csi.GetSnapshotResponse, error) {
	return nil, status.Errorf(codes.InvalidArgument, "method GetSnapshot not supported")
}

func (s *CSIService) ControllerExpandVolume(ctx context.Context, req *csi.ControllerExpandVolumeRequest) (*csi.ControllerExpandVolumeResponse, error) {
	if err := validateControllerExpandVolumeRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()
	capacityRange := req.GetCapacityRange()
	requiredBytes := capacityRange.GetRequiredBytes()

	// Get current volume status.
	getResp, err := s.volumeClient.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: id}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			return nil, status.Errorf(codes.NotFound, "volume %s not found", id)
		}
		return nil, status.Errorf(codes.Internal, "failed to get volume: %v", err)
	}

	vol := getResp.Msg.Volume

	// If the current volume is already large enough, return success.
	if vol.CapacityBytes >= requiredBytes {
		return &csi.ControllerExpandVolumeResponse{
			CapacityBytes:         vol.CapacityBytes,
			NodeExpansionRequired: true,
		}, nil
	}

	// Perform expansion via update volume.
	updateStruct, err := structpb.NewStruct(map[string]any{
		"id":             id,
		"capacity_bytes": float64(requiredBytes),
	})
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	updateResp, err := s.volumeClient.UpdateVolume(ctx, connect.NewRequest(&zfsilov1.UpdateVolumeRequest{
		Volume: updateStruct,
	}))
	if err != nil {
		return nil, mapError(err)
	}

	return &csi.ControllerExpandVolumeResponse{
		CapacityBytes:         updateResp.Msg.Volume.CapacityBytes,
		NodeExpansionRequired: true,
	}, nil
}

func (s *CSIService) ControllerGetVolume(ctx context.Context, req *csi.ControllerGetVolumeRequest) (*csi.ControllerGetVolumeResponse, error) {
	if err := validateControllerGetVolumeRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()

	resp, err := s.volumeClient.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: id}))
	if err != nil {
		return nil, mapErrorID(err)
	}

	vol := resp.Msg.Volume
	var publishedNodeIds []string
	if vol.ClientHost != nil && *vol.ClientHost != "" {
		publishedNodeIds = []string{*vol.ClientHost}
	}

	return &csi.ControllerGetVolumeResponse{
		Volume: &csi.Volume{
			VolumeId:      vol.Id,
			CapacityBytes: vol.CapacityBytes,
		},
		Status: &csi.ControllerGetVolumeResponse_VolumeStatus{
			PublishedNodeIds: publishedNodeIds,
		},
	}, nil
}

func (s *CSIService) ControllerModifyVolume(ctx context.Context, req *csi.ControllerModifyVolumeRequest) (*csi.ControllerModifyVolumeResponse, error) {
	if err := validateControllerModifyVolumeRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()
	mutableParams := req.GetMutableParameters()
	options := Parameters(mutableParams).Options()

	// Convert options to backend format (list of objects with key/value).
	zfsOptions := make([]any, 0, len(options))
	for _, opt := range options {
		zfsOptions = append(zfsOptions, map[string]any{
			"key":   opt.Key,
			"value": opt.Value,
		})
	}

	updateMap := map[string]any{
		"id":      id,
		"options": zfsOptions,
	}

	updateStruct, err := structpb.NewStruct(updateMap)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	_, err = s.volumeClient.UpdateVolume(ctx, connect.NewRequest(&zfsilov1.UpdateVolumeRequest{
		Volume: updateStruct,
	}))
	if err != nil {
		return nil, mapErrorID(err)
	}

	return &csi.ControllerModifyVolumeResponse{}, nil
}

func (s *CSIService) NodeStageVolume(ctx context.Context, req *csi.NodeStageVolumeRequest) (*csi.NodeStageVolumeResponse, error) {
	if err := validateNodeStageVolumeRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()
	stagingTargetPath := req.GetStagingTargetPath()

	// Get volume.
	getResp, err := s.volumeClient.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: id}))
	if err != nil {
		return nil, mapErrorID(err)
	}
	vol := getResp.Msg.Volume

	// If already staged, check if path matches.
	if vol.Status >= zfsilov1.Volume_STATUS_STAGED {
		if vol.StagingPath != nil && *vol.StagingPath == stagingTargetPath {
			return &csi.NodeStageVolumeResponse{}, nil
		}
		return nil, status.Errorf(codes.FailedPrecondition, "volume %s is already staged at %s", id, *vol.StagingPath)
	}

	// Ensure connected to this node.
	if vol.Status < zfsilov1.Volume_STATUS_CONNECTED || vol.ClientHost == nil || *vol.ClientHost != s.hostID {
		_, err := s.volumeClient.ConnectVolume(ctx, connect.NewRequest(&zfsilov1.ConnectVolumeRequest{
			Id:         id,
			ClientHost: s.hostID,
		}))
		if err != nil {
			return nil, mapError(err)
		}
	}

	// Stage volume.
	_, err = s.volumeClient.StageVolume(ctx, connect.NewRequest(&zfsilov1.StageVolumeRequest{
		Id:          id,
		StagingPath: stagingTargetPath,
	}))
	if err != nil {
		return nil, mapError(err)
	}

	return &csi.NodeStageVolumeResponse{}, nil
}

func (s *CSIService) NodeUnstageVolume(ctx context.Context, req *csi.NodeUnstageVolumeRequest) (*csi.NodeUnstageVolumeResponse, error) {
	if err := validateNodeUnstageVolumeRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()

	// Get volume status.
	getResp, err := s.volumeClient.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: id}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound || isErrorID(err) {
			return &csi.NodeUnstageVolumeResponse{}, nil
		}
		return nil, mapError(err)
	}

	vol := getResp.Msg.Volume

	// Unstage if staged.
	if vol.Status >= zfsilov1.Volume_STATUS_STAGED {
		_, err := s.volumeClient.UnstageVolume(ctx, connect.NewRequest(&zfsilov1.UnstageVolumeRequest{Id: id}))
		if err != nil {
			return nil, mapError(err)
		}
	}

	// Disconnect if connected to this node.
	if vol.Status >= zfsilov1.Volume_STATUS_CONNECTED && vol.ClientHost != nil {
		if *vol.ClientHost == s.hostID {
			_, err := s.volumeClient.DisconnectVolume(ctx, connect.NewRequest(&zfsilov1.DisconnectVolumeRequest{Id: id}))
			if err != nil {
				return nil, mapError(err)
			}
		}
	}

	return &csi.NodeUnstageVolumeResponse{}, nil
}

func (s *CSIService) NodePublishVolume(ctx context.Context, req *csi.NodePublishVolumeRequest) (*csi.NodePublishVolumeResponse, error) {
	if err := validateNodePublishVolumeRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()
	targetPath := req.GetTargetPath()

	// Mount volume.
	_, err := s.volumeClient.MountVolume(ctx, connect.NewRequest(&zfsilov1.MountVolumeRequest{
		Id:        id,
		MountPath: targetPath,
	}))
	if err != nil {
		return nil, mapError(err)
	}

	return &csi.NodePublishVolumeResponse{}, nil
}

func (s *CSIService) NodeUnpublishVolume(ctx context.Context, req *csi.NodeUnpublishVolumeRequest) (*csi.NodeUnpublishVolumeResponse, error) {
	if err := validateNodeUnpublishVolumeRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()
	targetPath := req.GetTargetPath()

	// Unmount volume.
	_, err := s.volumeClient.UnmountVolume(ctx, connect.NewRequest(&zfsilov1.UnmountVolumeRequest{
		Id:        id,
		MountPath: targetPath,
	}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound || isErrorID(err) {
			return &csi.NodeUnpublishVolumeResponse{}, nil
		}
		return nil, mapError(err)
	}

	return &csi.NodeUnpublishVolumeResponse{}, nil
}

func (s *CSIService) NodeGetVolumeStats(ctx context.Context, req *csi.NodeGetVolumeStatsRequest) (*csi.NodeGetVolumeStatsResponse, error) {
	if err := validateNodeGetVolumeStatsRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()
	volumePath := req.GetVolumePath()

	// Get volume status.
	getResp, err := s.volumeClient.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: id}))
	if err != nil {
		return nil, mapErrorID(err)
	}

	vol := getResp.Msg.Volume
	found := slices.Contains(vol.TargetPaths, volumePath)
	if !found {
		return nil, status.Errorf(codes.NotFound, "volume %s is not mounted at %s", id, volumePath)
	}

	// Get volume stats.
	statsResp, err := s.volumeClient.StatsVolume(ctx, connect.NewRequest(&zfsilov1.StatsVolumeRequest{Id: id}))
	if err != nil {
		return nil, mapError(err)
	}

	stats := statsResp.Msg.Stats
	usage := make([]*csi.VolumeUsage, 0, len(stats.Usage))
	for _, u := range stats.Usage {
		usage = append(usage, &csi.VolumeUsage{
			Total:     u.Total,
			Used:      u.Used,
			Available: u.Available,
			Unit:      csi.VolumeUsage_Unit(u.Unit),
		})
	}

	return &csi.NodeGetVolumeStatsResponse{
		Usage: usage,
	}, nil
}

func (s *CSIService) NodeExpandVolume(ctx context.Context, req *csi.NodeExpandVolumeRequest) (*csi.NodeExpandVolumeResponse, error) {
	if err := validateNodeExpandVolumeRequest(req); err != nil {
		return nil, err
	}

	id := req.GetVolumeId()

	// Fetch current volume status to get the updated capacity.
	// NOTE: The actual expansion (iscsi rescan and fs resize) is handled by the
	// UpdateVolume call which is triggered by ControllerExpandVolume.
	resp, err := s.volumeClient.GetVolume(ctx, connect.NewRequest(&zfsilov1.GetVolumeRequest{Id: id}))
	if err != nil {
		return nil, mapErrorID(err)
	}

	return &csi.NodeExpandVolumeResponse{
		CapacityBytes: resp.Msg.Volume.CapacityBytes,
	}, nil
}

func (s *CSIService) NodeGetCapabilities(ctx context.Context, req *csi.NodeGetCapabilitiesRequest) (*csi.NodeGetCapabilitiesResponse, error) {
	return &csi.NodeGetCapabilitiesResponse{
		Capabilities: []*csi.NodeServiceCapability{
			{
				Type: &csi.NodeServiceCapability_Rpc{
					Rpc: &csi.NodeServiceCapability_RPC{
						Type: csi.NodeServiceCapability_RPC_STAGE_UNSTAGE_VOLUME,
					},
				},
			},
			{
				Type: &csi.NodeServiceCapability_Rpc{
					Rpc: &csi.NodeServiceCapability_RPC{
						Type: csi.NodeServiceCapability_RPC_GET_VOLUME_STATS,
					},
				},
			},
			{
				Type: &csi.NodeServiceCapability_Rpc{
					Rpc: &csi.NodeServiceCapability_RPC{
						Type: csi.NodeServiceCapability_RPC_EXPAND_VOLUME,
					},
				},
			},
		},
	}, nil
}

func (s *CSIService) NodeGetInfo(ctx context.Context, req *csi.NodeGetInfoRequest) (*csi.NodeGetInfoResponse, error) {
	return &csi.NodeGetInfoResponse{NodeId: s.hostID}, nil
}

func (s *CSIService) authInterceptor() connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if s.secret != "" {
				req.Header().Set("Authorization", "Bearer "+s.secret)
			}
			return next(ctx, req)
		}
	})
}
