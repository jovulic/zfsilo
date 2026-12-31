package service_test

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/container-storage-interface/spec/lib/go/csi"
	zfsilov1 "github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1"
	"github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1/zfsilov1connect"
	"github.com/jovulic/zfsilo/csi/internal/service"
	"github.com/kubernetes-csi/csi-test/v5/pkg/sanity"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func wipeBackend(ctx context.Context, address, secret string) {
	httpClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	authInterceptor := connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if secret != "" {
				req.Header().Set("Authorization", "Bearer "+secret)
			}
			return next(ctx, req)
		}
	})

	client := zfsilov1connect.NewVolumeServiceClient(
		httpClient,
		address,
		connect.WithInterceptors(authInterceptor),
	)

	// List all volumes and delete them.
	resp, err := client.ListVolumes(ctx, connect.NewRequest(&zfsilov1.ListVolumesRequest{
		PageSize: 100,
	}))
	if err != nil {
		fmt.Printf("failed to list volumes for wipe: %v\n", err)
		return
	}

	for _, vol := range resp.Msg.Volumes {
		// Try to tear down if needed.
		if vol.Status >= zfsilov1.Volume_STATUS_MOUNTED {
			for _, path := range vol.TargetPaths {
				_, _ = client.UnmountVolume(ctx, connect.NewRequest(&zfsilov1.UnmountVolumeRequest{
					Id:        vol.Id,
					MountPath: path,
				}))
			}
		}
		if vol.Status >= zfsilov1.Volume_STATUS_STAGED {
			_, _ = client.UnstageVolume(ctx, connect.NewRequest(&zfsilov1.UnstageVolumeRequest{
				Id: vol.Id,
			}))
		}
		if vol.Status >= zfsilov1.Volume_STATUS_CONNECTED {
			_, _ = client.DisconnectVolume(ctx, connect.NewRequest(&zfsilov1.DisconnectVolumeRequest{
				Id: vol.Id,
			}))
		}
		if vol.Status >= zfsilov1.Volume_STATUS_PUBLISHED {
			_, _ = client.UnpublishVolume(ctx, connect.NewRequest(&zfsilov1.UnpublishVolumeRequest{
				Id: vol.Id,
			}))
		}

		_, err := client.DeleteVolume(ctx, connect.NewRequest(&zfsilov1.DeleteVolumeRequest{Id: vol.Id}))
		if err != nil {
			fmt.Printf("failed to delete volume %s during wipe: %v\n", vol.Id, err)
		}
	}
}

func TestCSISanity(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping CSI sanity tests in short mode")
	}

	RegisterFailHandler(Fail)
	RunSpecs(t, "CSI Sanity Suite")
}

var _ = Describe("CSIService Sanity", func() {
	for _, transport := range []string{"iscsi", "nvmeof"} {
		Context(fmt.Sprintf("with %s transport", transport), Ordered, func() {
			var (
				srv             *service.CSIService
				grpcServer      *grpc.Server
				endpoint        string
				stopChan        chan struct{}
				config          sanity.TestConfig
				zfsiloAddress   string
				secret          string
				nodeID          string
				parentDatasetID string
			)

			BeforeAll(func() {
				ctx := context.Background()

				zfsiloAddress = os.Getenv("ZFSILO_ADDRESS")
				if zfsiloAddress == "" {
					zfsiloAddress = "https://127.0.0.1:8080"
				}
				secret = os.Getenv("ZFSILO_SECRET")
				if secret == "" {
					secret = "sk_token"
				}

				wipeBackend(ctx, zfsiloAddress, secret)

				nodeID = os.Getenv("ZFSILO_NODE_ID")
				if nodeID == "" {
					nodeID = "hosts/hst_take"
				}

				parentDatasetID = os.Getenv("ZFSILO_PARENT_DATASET_ID")
				if parentDatasetID == "" {
					parentDatasetID = "tank"
				}
			})

			BeforeEach(func() {
				ctx := context.Background()

				// Clean up any existing directories from previous failed runs.
				_ = os.RemoveAll("/tmp/csi-mount")
				_ = os.RemoveAll("/tmp/csi-staging")

				srv = service.NewCSIService(service.CSIServiceConfig{
					Secret:        secret,
					ZFSiloAddress: zfsiloAddress,
					HostID:        nodeID,
				})

				err := srv.Start(ctx)
				Expect(err).NotTo(HaveOccurred())

				grpcServer = grpc.NewServer()
				csi.RegisterIdentityServer(grpcServer, srv)
				csi.RegisterControllerServer(grpcServer, srv)
				csi.RegisterNodeServer(grpcServer, srv)

				listener, err := net.Listen("tcp", "127.0.0.1:0")
				Expect(err).NotTo(HaveOccurred())
				endpoint = listener.Addr().String()

				stopChan = make(chan struct{})
				go func() {
					defer GinkgoRecover()
					err := grpcServer.Serve(listener)
					if err != nil && err != grpc.ErrServerStopped {
						fmt.Printf("grpc server failed: %v\n", err)
					}
					close(stopChan)
				}()

				// Initialize sanity config.
				config = sanity.NewTestConfig()
				config.Address = endpoint
				config.DialOptions = []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
				config.ControllerAddress = endpoint
				config.ControllerDialOptions = []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
				config.TestVolumeSize = 1024 * 1024 * 100 // 100MB
				config.TestVolumeParameters = map[string]string{
					"parent_dataset_id": parentDatasetID,
					"sparse":            "true",
					"transport":         transport,
					"storage_host":      "hosts/hst_give",
				}

				config.CreateTargetDir = func(path string) (string, error) {
					if err := os.MkdirAll(path, 0o755); err != nil {
						return "", err
					}
					return path, nil
				}
				config.RemoveTargetPath = func(path string) error {
					return os.RemoveAll(path)
				}
			})

			AfterEach(func() {
				ctx := context.Background()
				if grpcServer != nil {
					grpcServer.Stop()
					<-stopChan
				}
				if srv != nil {
					_ = srv.Stop(ctx)
				}
			})

			Describe("Sanity Tests", func() {
				sanity.GinkgoTest(&config)
			})
		})
	}
})

type fakeHostHandler struct {
	zfsilov1connect.UnimplementedHostServiceHandler

	getHost func(context.Context, *connect.Request[zfsilov1.GetHostRequest]) (*connect.Response[zfsilov1.GetHostResponse], error)
}

func (f *fakeHostHandler) GetHost(ctx context.Context, req *connect.Request[zfsilov1.GetHostRequest]) (*connect.Response[zfsilov1.GetHostResponse], error) {
	return f.getHost(ctx, req)
}

type fakeVolumeHandler struct {
	zfsilov1connect.UnimplementedVolumeServiceHandler

	createVolume  func(context.Context, *connect.Request[zfsilov1.CreateVolumeRequest]) (*connect.Response[zfsilov1.CreateVolumeResponse], error)
	getVolume     func(context.Context, *connect.Request[zfsilov1.GetVolumeRequest]) (*connect.Response[zfsilov1.GetVolumeResponse], error)
	deleteVolume  func(context.Context, *connect.Request[zfsilov1.DeleteVolumeRequest]) (*connect.Response[zfsilov1.DeleteVolumeResponse], error)
	publishVolume func(context.Context, *connect.Request[zfsilov1.PublishVolumeRequest]) (*connect.Response[zfsilov1.PublishVolumeResponse], error)
	connectVolume func(context.Context, *connect.Request[zfsilov1.ConnectVolumeRequest]) (*connect.Response[zfsilov1.ConnectVolumeResponse], error)
}

func (f *fakeVolumeHandler) CreateVolume(ctx context.Context, req *connect.Request[zfsilov1.CreateVolumeRequest]) (*connect.Response[zfsilov1.CreateVolumeResponse], error) {
	return f.createVolume(ctx, req)
}

func (f *fakeVolumeHandler) GetVolume(ctx context.Context, req *connect.Request[zfsilov1.GetVolumeRequest]) (*connect.Response[zfsilov1.GetVolumeResponse], error) {
	return f.getVolume(ctx, req)
}

func (f *fakeVolumeHandler) DeleteVolume(ctx context.Context, req *connect.Request[zfsilov1.DeleteVolumeRequest]) (*connect.Response[zfsilov1.DeleteVolumeResponse], error) {
	return f.deleteVolume(ctx, req)
}

func (f *fakeVolumeHandler) PublishVolume(ctx context.Context, req *connect.Request[zfsilov1.PublishVolumeRequest]) (*connect.Response[zfsilov1.PublishVolumeResponse], error) {
	return f.publishVolume(ctx, req)
}

func (f *fakeVolumeHandler) ConnectVolume(ctx context.Context, req *connect.Request[zfsilov1.ConnectVolumeRequest]) (*connect.Response[zfsilov1.ConnectVolumeResponse], error) {
	return f.connectVolume(ctx, req)
}

func newTestCSIService(t *testing.T, hostHandler zfsilov1connect.HostServiceHandler, volumeHandler zfsilov1connect.VolumeServiceHandler) *service.CSIService {
	t.Helper()
	mux := http.NewServeMux()
	hPath, hHandler := zfsilov1connect.NewHostServiceHandler(hostHandler)
	mux.Handle(hPath, hHandler)
	vPath, vHandler := zfsilov1connect.NewVolumeServiceHandler(volumeHandler)
	mux.Handle(vPath, vHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	csiSvc := service.NewCSIService(service.CSIServiceConfig{
		Secret:        "test-secret",
		ZFSiloAddress: srv.URL,
		HostID:        "hosts/hst_node",
	})
	if err := csiSvc.Start(context.Background()); err != nil {
		t.Fatalf("failed to start CSIService: %v", err)
	}
	t.Cleanup(func() { _ = csiSvc.Stop(context.Background()) })
	return csiSvc
}

func blockCapability() *csi.VolumeCapability {
	return &csi.VolumeCapability{
		AccessType: &csi.VolumeCapability_Block{
			Block: &csi.VolumeCapability_BlockVolume{},
		},
		AccessMode: &csi.VolumeCapability_AccessMode{
			Mode: csi.VolumeCapability_AccessMode_SINGLE_NODE_WRITER,
		},
	}
}

func TestControllerPublishVolumeNodeCheck(t *testing.T) {
	ctx := context.Background()

	t.Run("missing hosts prefix returns NotFound without calling GetHost or PublishVolume", func(t *testing.T) {
		var mu sync.Mutex
		var getHostCalled, publishCalled bool

		svc := newTestCSIService(t,
			&fakeHostHandler{
				getHost: func(_ context.Context, _ *connect.Request[zfsilov1.GetHostRequest]) (*connect.Response[zfsilov1.GetHostResponse], error) {
					mu.Lock()
					getHostCalled = true
					mu.Unlock()
					return nil, errors.New("unexpected GetHost")
				},
			},
			&fakeVolumeHandler{
				getVolume: func(_ context.Context, _ *connect.Request[zfsilov1.GetVolumeRequest]) (*connect.Response[zfsilov1.GetVolumeResponse], error) {
					return connect.NewResponse(&zfsilov1.GetVolumeResponse{
						Volume: &zfsilov1.Volume{Id: "vol_1"},
					}), nil
				},
				publishVolume: func(_ context.Context, _ *connect.Request[zfsilov1.PublishVolumeRequest]) (*connect.Response[zfsilov1.PublishVolumeResponse], error) {
					mu.Lock()
					publishCalled = true
					mu.Unlock()
					return nil, errors.New("unexpected PublishVolume")
				},
			},
		)

		_, err := svc.ControllerPublishVolume(ctx, &csi.ControllerPublishVolumeRequest{
			VolumeId:         "vol_1",
			NodeId:           "bare-node",
			VolumeCapability: blockCapability(),
		})
		if status.Code(err) != codes.NotFound {
			t.Fatalf("expected codes.NotFound, got %v (%v)", status.Code(err), err)
		}
		if getHostCalled || publishCalled {
			t.Fatalf("expected neither GetHost nor PublishVolume to be called (getHost=%v publish=%v)", getHostCalled, publishCalled)
		}
	})

	t.Run("unregistered nodeID returns NotFound without calling PublishVolume", func(t *testing.T) {
		var gotHostID string
		var publishCalled bool

		svc := newTestCSIService(t,
			&fakeHostHandler{
				getHost: func(_ context.Context, req *connect.Request[zfsilov1.GetHostRequest]) (*connect.Response[zfsilov1.GetHostResponse], error) {
					gotHostID = req.Msg.Id
					return nil, connect.NewError(connect.CodeNotFound, errors.New("host does not exist"))
				},
			},
			&fakeVolumeHandler{
				getVolume: func(_ context.Context, _ *connect.Request[zfsilov1.GetVolumeRequest]) (*connect.Response[zfsilov1.GetVolumeResponse], error) {
					return connect.NewResponse(&zfsilov1.GetVolumeResponse{
						Volume: &zfsilov1.Volume{Id: "vol_1"},
					}), nil
				},
				publishVolume: func(_ context.Context, _ *connect.Request[zfsilov1.PublishVolumeRequest]) (*connect.Response[zfsilov1.PublishVolumeResponse], error) {
					publishCalled = true
					return nil, errors.New("unexpected PublishVolume")
				},
			},
		)

		_, err := svc.ControllerPublishVolume(ctx, &csi.ControllerPublishVolumeRequest{
			VolumeId:         "vol_1",
			NodeId:           "hosts/hst_missing",
			VolumeCapability: blockCapability(),
		})
		if status.Code(err) != codes.NotFound {
			t.Fatalf("expected codes.NotFound, got %v (%v)", status.Code(err), err)
		}
		if gotHostID != "hst_missing" {
			t.Fatalf("expected GetHost id hst_missing, got %q", gotHostID)
		}
		if publishCalled {
			t.Fatal("expected PublishVolume not to be called")
		}
	})

	t.Run("malformed host id error maps to NotFound", func(t *testing.T) {
		var publishCalled bool

		svc := newTestCSIService(t,
			&fakeHostHandler{
				getHost: func(_ context.Context, _ *connect.Request[zfsilov1.GetHostRequest]) (*connect.Response[zfsilov1.GetHostResponse], error) {
					return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid host id"))
				},
			},
			&fakeVolumeHandler{
				getVolume: func(_ context.Context, _ *connect.Request[zfsilov1.GetVolumeRequest]) (*connect.Response[zfsilov1.GetVolumeResponse], error) {
					return connect.NewResponse(&zfsilov1.GetVolumeResponse{
						Volume: &zfsilov1.Volume{Id: "vol_1"},
					}), nil
				},
				publishVolume: func(_ context.Context, _ *connect.Request[zfsilov1.PublishVolumeRequest]) (*connect.Response[zfsilov1.PublishVolumeResponse], error) {
					publishCalled = true
					return nil, errors.New("unexpected PublishVolume")
				},
			},
		)

		_, err := svc.ControllerPublishVolume(ctx, &csi.ControllerPublishVolumeRequest{
			VolumeId:         "vol_1",
			NodeId:           "hosts/bad",
			VolumeCapability: blockCapability(),
		})
		if status.Code(err) != codes.NotFound {
			t.Fatalf("expected codes.NotFound, got %v (%v)", status.Code(err), err)
		}
		if publishCalled {
			t.Fatal("expected PublishVolume not to be called")
		}
	})

	t.Run("non-NotFound GetHost error propagates via mapError without calling PublishVolume", func(t *testing.T) {
		var publishCalled bool

		svc := newTestCSIService(t,
			&fakeHostHandler{
				getHost: func(_ context.Context, _ *connect.Request[zfsilov1.GetHostRequest]) (*connect.Response[zfsilov1.GetHostResponse], error) {
					return nil, connect.NewError(connect.CodeUnavailable, errors.New("backend unavailable"))
				},
			},
			&fakeVolumeHandler{
				getVolume: func(_ context.Context, _ *connect.Request[zfsilov1.GetVolumeRequest]) (*connect.Response[zfsilov1.GetVolumeResponse], error) {
					return connect.NewResponse(&zfsilov1.GetVolumeResponse{
						Volume: &zfsilov1.Volume{Id: "vol_1"},
					}), nil
				},
				publishVolume: func(_ context.Context, _ *connect.Request[zfsilov1.PublishVolumeRequest]) (*connect.Response[zfsilov1.PublishVolumeResponse], error) {
					publishCalled = true
					return nil, errors.New("unexpected PublishVolume")
				},
			},
		)

		_, err := svc.ControllerPublishVolume(ctx, &csi.ControllerPublishVolumeRequest{
			VolumeId:         "vol_1",
			NodeId:           "hosts/hst_take",
			VolumeCapability: blockCapability(),
		})
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("expected codes.Unavailable, got %v (%v)", status.Code(err), err)
		}
		if publishCalled {
			t.Fatal("expected PublishVolume not to be called")
		}
	})

	t.Run("valid node with nil VolumeContext falls back to vol.ServerHost", func(t *testing.T) {
		var gotServerHost string
		var gotTransport zfsilov1.Volume_Transport
		var connectCalled bool

		svc := newTestCSIService(t,
			&fakeHostHandler{
				getHost: func(_ context.Context, _ *connect.Request[zfsilov1.GetHostRequest]) (*connect.Response[zfsilov1.GetHostResponse], error) {
					return connect.NewResponse(&zfsilov1.GetHostResponse{
						Host: &zfsilov1.Host{Id: "hst_take", Name: "hosts/hst_take"},
					}), nil
				},
			},
			&fakeVolumeHandler{
				getVolume: func(_ context.Context, _ *connect.Request[zfsilov1.GetVolumeRequest]) (*connect.Response[zfsilov1.GetVolumeResponse], error) {
					return connect.NewResponse(&zfsilov1.GetVolumeResponse{
						Volume: &zfsilov1.Volume{
							Id:         "vol_1",
							ServerHost: proto.String("hosts/hst_give"),
							Transport:  zfsilov1.Volume_TRANSPORT_NVMEOF_TCP.Enum(),
						},
					}), nil
				},
				publishVolume: func(_ context.Context, req *connect.Request[zfsilov1.PublishVolumeRequest]) (*connect.Response[zfsilov1.PublishVolumeResponse], error) {
					gotServerHost = req.Msg.ServerHost
					gotTransport = req.Msg.Transport
					return connect.NewResponse(&zfsilov1.PublishVolumeResponse{
						Volume: &zfsilov1.Volume{Id: "vol_1"},
					}), nil
				},
				connectVolume: func(_ context.Context, req *connect.Request[zfsilov1.ConnectVolumeRequest]) (*connect.Response[zfsilov1.ConnectVolumeResponse], error) {
					connectCalled = true
					return connect.NewResponse(&zfsilov1.ConnectVolumeResponse{
						Volume: &zfsilov1.Volume{
							Id:         "vol_1",
							ClientHost: proto.String(req.Msg.ClientHost),
						},
					}), nil
				},
			},
		)

		_, err := svc.ControllerPublishVolume(ctx, &csi.ControllerPublishVolumeRequest{
			VolumeId:         "vol_1",
			NodeId:           "hosts/hst_take",
			VolumeCapability: blockCapability(),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotServerHost != "hosts/hst_give" {
			t.Fatalf("expected fallback serverHost hosts/hst_give, got %q", gotServerHost)
		}
		if gotTransport != zfsilov1.Volume_TRANSPORT_NVMEOF_TCP {
			t.Fatalf("expected NVMEOF_TCP transport, got %v", gotTransport)
		}
		if !connectCalled {
			t.Fatal("expected ConnectVolume to be called")
		}
	})

	t.Run("PublishVolume InvalidArgument without id substring stays InvalidArgument", func(t *testing.T) {
		svc := newTestCSIService(t,
			&fakeHostHandler{
				getHost: func(_ context.Context, _ *connect.Request[zfsilov1.GetHostRequest]) (*connect.Response[zfsilov1.GetHostResponse], error) {
					return connect.NewResponse(&zfsilov1.GetHostResponse{
						Host: &zfsilov1.Host{Id: "hst_take", Name: "hosts/hst_take"},
					}), nil
				},
			},
			&fakeVolumeHandler{
				getVolume: func(_ context.Context, _ *connect.Request[zfsilov1.GetVolumeRequest]) (*connect.Response[zfsilov1.GetVolumeResponse], error) {
					return connect.NewResponse(&zfsilov1.GetVolumeResponse{
						Volume: &zfsilov1.Volume{Id: "vol_1"},
					}), nil
				},
				publishVolume: func(_ context.Context, _ *connect.Request[zfsilov1.PublishVolumeRequest]) (*connect.Response[zfsilov1.PublishVolumeResponse], error) {
					return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("server host must not be empty"))
				},
			},
		)

		_, err := svc.ControllerPublishVolume(ctx, &csi.ControllerPublishVolumeRequest{
			VolumeId:         "vol_1",
			NodeId:           "hosts/hst_take",
			VolumeCapability: blockCapability(),
		})
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("expected codes.InvalidArgument, got %v (%v)", status.Code(err), err)
		}
	})

	t.Run("DeleteVolume does not swallow non-ID InvalidArgument error", func(t *testing.T) {
		svc := newTestCSIService(t,
			&fakeHostHandler{},
			&fakeVolumeHandler{
				deleteVolume: func(_ context.Context, _ *connect.Request[zfsilov1.DeleteVolumeRequest]) (*connect.Response[zfsilov1.DeleteVolumeResponse], error) {
					return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("volume is published"))
				},
			},
		)

		_, err := svc.DeleteVolume(ctx, &csi.DeleteVolumeRequest{
			VolumeId: "vol_1",
		})
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("expected codes.InvalidArgument, got %v (%v)", status.Code(err), err)
		}
	})

	t.Run("CreateVolume stores transport in VolumeContext and ControllerPublishVolume preserves it after unpublish", func(t *testing.T) {
		var gotTransport zfsilov1.Volume_Transport
		svc := newTestCSIService(t,
			&fakeHostHandler{
				getHost: func(_ context.Context, _ *connect.Request[zfsilov1.GetHostRequest]) (*connect.Response[zfsilov1.GetHostResponse], error) {
					return connect.NewResponse(&zfsilov1.GetHostResponse{
						Host: &zfsilov1.Host{Id: "hst_take", Name: "hosts/hst_take"},
					}), nil
				},
			},
			&fakeVolumeHandler{
				createVolume: func(_ context.Context, req *connect.Request[zfsilov1.CreateVolumeRequest]) (*connect.Response[zfsilov1.CreateVolumeResponse], error) {
					return connect.NewResponse(&zfsilov1.CreateVolumeResponse{
						Volume: &zfsilov1.Volume{
							Id:            req.Msg.Volume.Id,
							CapacityBytes: req.Msg.Volume.CapacityBytes,
							Transport:     req.Msg.Volume.Transport,
						},
					}), nil
				},
				getVolume: func(_ context.Context, _ *connect.Request[zfsilov1.GetVolumeRequest]) (*connect.Response[zfsilov1.GetVolumeResponse], error) {
					return connect.NewResponse(&zfsilov1.GetVolumeResponse{
						Volume: &zfsilov1.Volume{
							Id:         "vol_nvme",
							ServerHost: proto.String("hosts/hst_give"),
							Transport:  nil, // Cleared by UnpublishVolume.
						},
					}), nil
				},
				publishVolume: func(_ context.Context, req *connect.Request[zfsilov1.PublishVolumeRequest]) (*connect.Response[zfsilov1.PublishVolumeResponse], error) {
					gotTransport = req.Msg.Transport
					return connect.NewResponse(&zfsilov1.PublishVolumeResponse{
						Volume: &zfsilov1.Volume{Id: "vol_nvme"},
					}), nil
				},
				connectVolume: func(_ context.Context, req *connect.Request[zfsilov1.ConnectVolumeRequest]) (*connect.Response[zfsilov1.ConnectVolumeResponse], error) {
					return connect.NewResponse(&zfsilov1.ConnectVolumeResponse{
						Volume: &zfsilov1.Volume{
							Id:         "vol_nvme",
							ClientHost: proto.String(req.Msg.ClientHost),
						},
					}), nil
				},
			},
		)

		createResp, err := svc.CreateVolume(ctx, &csi.CreateVolumeRequest{
			Name:               "nvme",
			VolumeCapabilities: []*csi.VolumeCapability{blockCapability()},
			Parameters: map[string]string{
				"parent_dataset_id": "tank",
				"transport":         "nvmeof",
				"storage_host":      "hosts/hst_give",
			},
		})
		if err != nil {
			t.Fatalf("unexpected CreateVolume error: %v", err)
		}
		if createResp.Volume.VolumeContext["transport"] != "nvmeof_tcp" {
			t.Fatalf("expected VolumeContext[transport]=nvmeof_tcp, got %q", createResp.Volume.VolumeContext["transport"])
		}

		_, err = svc.ControllerPublishVolume(ctx, &csi.ControllerPublishVolumeRequest{
			VolumeId:         "vol_nvme",
			NodeId:           "hosts/hst_take",
			VolumeCapability: blockCapability(),
			VolumeContext:    createResp.Volume.VolumeContext,
		})
		if err != nil {
			t.Fatalf("unexpected ControllerPublishVolume error: %v", err)
		}
		if gotTransport != zfsilov1.Volume_TRANSPORT_NVMEOF_TCP {
			t.Fatalf("expected NVMEOF_TCP transport on re-attach, got %v", gotTransport)
		}

		_, err = svc.ControllerPublishVolume(ctx, &csi.ControllerPublishVolumeRequest{
			VolumeId:         "vol_nvme",
			NodeId:           "hosts/hst_take",
			VolumeCapability: blockCapability(),
			VolumeContext:    map[string]string{"transport": "bogus"},
		})
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("expected codes.InvalidArgument for invalid VolumeContext[transport], got %v (%v)", status.Code(err), err)
		}
	})
}
