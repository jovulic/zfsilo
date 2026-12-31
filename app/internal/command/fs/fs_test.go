package fs_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jovulic/zfsilo/app/internal/command/fs"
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

var giveHostConfig = command.RemoteExecutorConfig{
	Address:  "127.0.0.1",
	Port:     9000,
	Username: "root",
	Password: "",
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

func TestFormat(t *testing.T) {
	ctx := context.Background()
	executor := newTestExecutor(t, giveHostConfig)

	zfsClient := zfs.With(executor)
	mkfsClient := fs.With(executor)

	volName := fmt.Sprintf("tank/test-mkfs-%d", time.Now().UnixNano())
	volSize := uint64(10 * mb)

	// Create a ZFS volume to get a block device.
	err := zfsClient.CreateVolume(ctx, zfs.CreateVolumeArguments{Name: volName, Size: volSize})
	require.NoError(t, err, "failed to create zfs volume for mkfs test")

	devicePath := fmt.Sprintf("/dev/zvol/%s", volName)
	defer func() {
		// Use the Mkfs client's Clear method to wipe filesystem signatures
		// before destroying the ZFS volume. Errors from Clear are ignored
		// in defer as the goal is to cleanup the volume regardless.
		_ = mkfsClient.Clear(ctx, fs.ClearArguments{Device: devicePath})

		err := zfsClient.DestroyVolume(ctx, zfs.DestroyVolumeArguments{Name: volName})
		require.NoError(t, err, "failed to destroy zfs volume")
	}()

	// Format the device with ext4, waiting for it to be ready.
	err = mkfsClient.Format(ctx, fs.FormatArguments{
		Device:        devicePath,
		WaitForDevice: true,
	})
	require.NoError(t, err)

	// Verify that the device is formatted as ext4.
	blkidCmd := fmt.Sprintf("blkid -s TYPE -o value %s", devicePath)
	result, err := executor.Exec(ctx, blkidCmd)
	require.NoError(t, err, "failed to execute blkid to verify filesystem type")
	fsType := strings.TrimSpace(result.Stdout)
	require.Equal(t, "ext4", fsType, "filesystem type should be ext4 after formatting")
}

func TestWaitForDeviceHonorsContextCancellation(t *testing.T) {
	client := fs.With(stubExecutor(func(_ context.Context, _ string) (*command.CommandResult, error) {
		return &command.CommandResult{Stdout: "", ExitCode: 0}, nil
	}))

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	_, err := client.WaitForDevice(ctx, fs.WaitForDeviceArguments{
		Device:       "/dev/disk/by-id/missing",
		Timeout:      10 * time.Second,
		PollInterval: 5 * time.Second,
	})
	elapsed := time.Since(start)

	require.Error(t, err)
	assert.True(t, errors.Is(err, context.Canceled))
	assert.Less(t, elapsed, time.Second)
}

func TestWaitForDeviceInternalTimeoutDoesNotWrapDeadlineExceeded(t *testing.T) {
	client := fs.With(stubExecutor(func(_ context.Context, _ string) (*command.CommandResult, error) {
		return &command.CommandResult{Stdout: "", ExitCode: 0}, nil
	}))

	_, err := client.WaitForDevice(context.Background(), fs.WaitForDeviceArguments{
		Device:       "/dev/disk/by-id/missing",
		Timeout:      40 * time.Millisecond,
		PollInterval: 10 * time.Millisecond,
	})
	require.Error(t, err)
	assert.False(t, errors.Is(err, context.DeadlineExceeded))
	assert.Contains(t, err.Error(), "timed out waiting for device")

	parentCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err = client.WaitForDevice(parentCtx, fs.WaitForDeviceArguments{
		Device:       "/dev/disk/by-id/missing",
		Timeout:      10 * time.Second,
		PollInterval: 10 * time.Millisecond,
	})
	require.Error(t, err)
	assert.True(t, errors.Is(err, context.DeadlineExceeded))
}
