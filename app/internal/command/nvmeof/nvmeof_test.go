package nvmeof_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jovulic/zfsilo/app/internal/command/nvmeof"
	"github.com/jovulic/zfsilo/app/internal/command/zfs"
	"github.com/jovulic/zfsilo/lib/command"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubExecutor func(ctx context.Context, cmd string) (*command.CommandResult, error)

func (s stubExecutor) Exec(ctx context.Context, cmd string) (*command.CommandResult, error) {
	return s(ctx, cmd)
}

const mb = 1 << 20

func generateNQN(domain string, date time.Time, hostname string) string {
	parts := strings.Split(domain, ".")
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return fmt.Sprintf("nqn.%s.%s:%s", date.Format("2006-01"), strings.Join(parts, "."), hostname)
}

func generateVolumeNQN(hostNQN string, volumeID string) string {
	res := fmt.Sprintf("%s:%s", hostNQN, volumeID)
	res = strings.ToLower(res)
	res = strings.ReplaceAll(res, "_", "-")
	return res
}

var giveHostConfig = command.RemoteExecutorConfig{
	Address:  "127.0.0.1",
	Port:     9000,
	Username: "root",
	Password: "",
}

var takeHostConfig = command.RemoteExecutorConfig{
	Address:  "127.0.0.1",
	Port:     9100,
	Username: "root",
	Password: "",
}

type testClients struct {
	giveZfs    zfs.ZFS
	giveNVMeOF nvmeof.NVMeOF
	takeNVMeOF nvmeof.NVMeOF
}

func newTestExecutor(t *testing.T, config command.RemoteExecutorConfig) command.Executor {
	if testing.Short() {
		t.Skip("skipping test that requires remote executor in short mode")
	}

	executor := command.NewRemoteExecutor(config)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := executor.Startup(ctx); err != nil {
		t.Fatalf("failed to start remote executor for %s:%d: %v", config.Address, config.Port, err)
	}

	t.Cleanup(func() {
		executor.Shutdown(context.Background())
	})

	return executor
}

func newTestClients(t *testing.T) *testClients {
	if testing.Short() {
		t.Skip("skipping test that requires remote infrastructure in short mode")
	}

	giveExecutor := newTestExecutor(t, giveHostConfig)
	takeExecutor := newTestExecutor(t, takeHostConfig)

	// It seems like MicroVM does not load the kernel modules automatically?
	ctx := context.Background()
	_, _ = giveExecutor.Exec(ctx, "modprobe nvmet nvmet-tcp")
	_, _ = takeExecutor.Exec(ctx, "modprobe nvme-tcp nvme-fabrics")

	return &testClients{
		giveZfs:    zfs.With(giveExecutor),
		giveNVMeOF: nvmeof.With(giveExecutor),
		takeNVMeOF: nvmeof.With(takeExecutor),
	}
}

func TestGenerateNQN(t *testing.T) {
	type fields struct {
		domain    string
		ownerTime time.Time
		hostname  string
	}
	tests := []struct {
		name   string
		fields fields
		want   string
	}{
		{
			name: "nominal",
			fields: fields{
				domain:    "nvmexpress.org",
				ownerTime: time.Date(2014, 8, 1, 0, 0, 0, 0, time.UTC),
				hostname:  "give",
			},
			want: "nqn.2014-08.org.nvmexpress:give",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := generateNQN(tt.fields.domain, tt.fields.ownerTime, tt.fields.hostname)
			if got != tt.want {
				t.Errorf("generateNQN() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGenerateVolumeNQN(t *testing.T) {
	type args struct {
		hostNQN    string
		volumeName string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{
			name: "nominal",
			args: args{
				hostNQN:    "nqn.2014-08.org.nvmexpress:give",
				volumeName: "tank-ivol",
			},
			want: "nqn.2014-08.org.nvmexpress:give:tank-ivol",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := generateVolumeNQN(tt.args.hostNQN, tt.args.volumeName)
			if got != tt.want {
				t.Errorf("generateVolumeNQN() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPublishAndUnpublishVolume(t *testing.T) {
	ctx := context.Background()

	clients := newTestClients(t)

	volName := "tank/test-nvme-pub-unpub"
	devPath := fmt.Sprintf("/dev/zvol/%s", volName)
	targetNQN := nvmeof.NQN("nqn.2014-08.org.nvmexpress:give:test-nvme-pub-unpub")

	// Create ZFS volume.
	err := clients.giveZfs.CreateVolume(ctx, zfs.CreateVolumeArguments{Name: volName, Size: mb})
	require.NoError(t, err)

	defer func() {
		// Cleanup ZFS volume.
		err := clients.giveZfs.DestroyVolume(ctx, zfs.DestroyVolumeArguments{Name: volName})
		require.NoError(t, err, "zfs volume cleanup failed")
	}()

	// Publish volume.
	err = clients.giveNVMeOF.PublishVolume(ctx, nvmeof.PublishVolumeArguments{
		VolumeID:   "test-nvme-pub-unpub",
		DevicePath: devPath,
		TargetNQN:  targetNQN,
	})
	require.NoError(t, err)

	// Unpublish volume.
	err = clients.giveNVMeOF.UnpublishVolume(ctx, nvmeof.UnpublishVolumeArguments{
		TargetNQN: targetNQN,
	})
	require.NoError(t, err)
}

func TestConnectAndDisconnectTarget(t *testing.T) {
	ctx := context.Background()

	clients := newTestClients(t)

	volName := "tank/test-nvme-conn-disconn"
	volIdentifier := "test-nvme-conn-disconn"
	devPath := fmt.Sprintf("/dev/zvol/%s", volName)
	targetNQN := nvmeof.NQN(fmt.Sprintf("nqn.2014-08.org.nvmexpress:give:%s", volIdentifier))
	initiatorNQN := nvmeof.NQN("nqn.2014-08.org.nvmexpress:take")
	initiatorPassword := "initiator-secret-pass"
	targetPassword := "target-mutual-pass"
	targetEndpoint := "$(dig +short give)"

	// Create ZFS volume.
	err := clients.giveZfs.CreateVolume(ctx, zfs.CreateVolumeArguments{Name: volName, Size: mb})
	require.NoError(t, err)

	defer func() {
		// Cleanup ZFS volume.
		err := clients.giveZfs.DestroyVolume(ctx, zfs.DestroyVolumeArguments{Name: volName})
		require.NoError(t, err, "zfs volume cleanup failed")
	}()

	// Publish volume.
	err = clients.giveNVMeOF.PublishVolume(ctx, nvmeof.PublishVolumeArguments{
		VolumeID:   volIdentifier,
		DevicePath: devPath,
		TargetNQN:  targetNQN,
	})
	require.NoError(t, err)

	defer func() {
		// Cleanup NVMe publish.
		err := clients.giveNVMeOF.UnpublishVolume(ctx, nvmeof.UnpublishVolumeArguments{
			TargetNQN: targetNQN,
		})
		require.NoError(t, err, "nvmeof unpublish cleanup failed")
	}()

	// Authorize initiator on target side.
	err = clients.giveNVMeOF.Authorize(ctx, nvmeof.AuthorizeArguments{
		TargetNQN:         targetNQN,
		InitiatorNQN:      initiatorNQN,
		InitiatorPassword: initiatorPassword,
		TargetPassword:    targetPassword,
	})
	require.NoError(t, err)

	defer func() {
		// Cleanup NVMe authorization.
		err := clients.giveNVMeOF.Unauthorize(ctx, nvmeof.UnauthorizeArguments{
			TargetNQN:    targetNQN,
			InitiatorNQN: initiatorNQN,
		})
		require.NoError(t, err, "nvmeof unauthorize cleanup failed")
	}()

	// Connect to target.
	err = clients.takeNVMeOF.ConnectTarget(ctx, nvmeof.ConnectTargetArguments{
		TargetNQN:         targetNQN,
		TargetAddress:     targetEndpoint,
		InitiatorNQN:      initiatorNQN,
		InitiatorPassword: initiatorPassword,
		TargetPassword:    targetPassword,
	})
	require.NoError(t, err)

	// Disconnect from target.
	err = clients.takeNVMeOF.DisconnectTarget(ctx, nvmeof.DisconnectTargetArguments{
		TargetNQN: targetNQN,
	})
	require.NoError(t, err)
}

func TestGenerateDHCHAPKey(t *testing.T) {
	tests := []struct {
		name     string
		password string
		want     string
	}{
		{
			name:     "empty password",
			password: "",
			want:     "",
		},
		{
			name:     "traditional password",
			password: "password123",
			want:     "DHHC-1:00:75K3eLr+dx6JJFuJ7LwIpEpOFmwGZZkRiB84PURz6U+rMwWD:",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := nvmeof.GenerateDHCHAPKey(tt.password)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestUnauthorizeToleratesSharedHostDir(t *testing.T) {
	var gotCmd string
	client := nvmeof.With(stubExecutor(func(_ context.Context, cmd string) (*command.CommandResult, error) {
		gotCmd = cmd
		return &command.CommandResult{ExitCode: 0}, nil
	}))

	err := client.Unauthorize(context.Background(), nvmeof.UnauthorizeArguments{
		TargetNQN:    "nqn.2014-08.org.nvmexpress:give:vol-1",
		InitiatorNQN: "nqn.2014-08.org.nvmexpress:take",
	})
	require.NoError(t, err)
	assert.Contains(t, gotCmd, "rm -f /sys/kernel/config/nvmet/subsystems/nqn.2014-08.org.nvmexpress:give:vol-1/allowed_hosts/nqn.2014-08.org.nvmexpress:take &&")
	assert.Contains(t, gotCmd, "(rmdir /sys/kernel/config/nvmet/hosts/nqn.2014-08.org.nvmexpress:take 2>/dev/null || true)")
}
