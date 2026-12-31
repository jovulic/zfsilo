package mount_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jovulic/zfsilo/app/internal/command/mount"
	"github.com/jovulic/zfsilo/lib/command"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubExecutor func(ctx context.Context, cmd string) (*command.CommandResult, error)

func (s stubExecutor) Exec(ctx context.Context, cmd string) (*command.CommandResult, error) {
	return s(ctx, cmd)
}

// The test host for mount tests runs on port 2222.
var testHostConfig = command.RemoteExecutorConfig{
	Address:  "127.0.0.1",
	Port:     2222,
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

func TestMountAndUmount(t *testing.T) {
	ctx := context.Background()
	executor := newTestExecutor(t, testHostConfig)
	mountClient := mount.With(executor)

	sourcePath := fmt.Sprintf("/tmp/mount-test-src-%d", time.Now().UnixNano())
	targetPath := fmt.Sprintf("/tmp/mount-test-target-%d", time.Now().UnixNano())

	// Create source and target directories.
	_, err := executor.Exec(ctx, fmt.Sprintf("mkdir -p %s %s", sourcePath, targetPath))
	require.NoError(t, err)

	// Cleanup.
	defer func() {
		// Unmount if it's still mounted.
		notMounted, err := mountClient.IsMounted(ctx, targetPath)
		if err == nil && !notMounted {
			_ = mountClient.Umount(ctx, mount.UmountArguments{Path: targetPath})
		}
		// Remove directories.
		_, _ = executor.Exec(ctx, fmt.Sprintf("rm -rf %s %s", sourcePath, targetPath))
	}()

	// Verify target is not a mountpoint initially.
	mounted, err := mountClient.IsMounted(ctx, targetPath)
	require.NoError(t, err)
	require.False(t, mounted, "target path should not be a mountpoint initially")

	// Perform a bind mount.
	err = mountClient.Mount(ctx, mount.MountArguments{
		SourcePath: sourcePath,
		TargetPath: targetPath,
		Options:    []string{"bind", "defaults"},
	})
	require.NoError(t, err)

	// 3. Verify target is now a mountpoint.
	mounted, err = mountClient.IsMounted(ctx, targetPath)
	require.NoError(t, err)
	require.True(t, mounted, "target path should be a mountpoint after mount")

	// Unmount the target.
	err = mountClient.Umount(ctx, mount.UmountArguments{Path: targetPath})
	require.NoError(t, err)

	// Verify target is no longer a mountpoint.
	mounted, err = mountClient.IsMounted(ctx, targetPath)
	require.NoError(t, err)
	require.False(t, mounted, "target path should not be a mountpoint after umount")
}

func TestIsMountedErrorClassification(t *testing.T) {
	exitErr := errors.New("exit error")

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name      string
		ctx       context.Context
		res       *command.CommandResult
		execErr   error
		wantMount bool
		wantErr   bool
	}{
		{
			name:      "exit 0 is mounted",
			ctx:       context.Background(),
			res:       &command.CommandResult{ExitCode: 0},
			wantMount: true,
		},
		{
			name:      "exit 1 is not mounted",
			ctx:       context.Background(),
			res:       &command.CommandResult{ExitCode: 1},
			execErr:   exitErr,
			wantMount: false,
		},
		{
			name:      "exit 32 is not mounted",
			ctx:       context.Background(),
			res:       &command.CommandResult{ExitCode: 32},
			execErr:   exitErr,
			wantMount: false,
		},
		{
			name:    "exit 126 is error",
			ctx:     context.Background(),
			res:     &command.CommandResult{ExitCode: 126, Stderr: "permission denied"},
			execErr: exitErr,
			wantErr: true,
		},
		{
			name:    "exit 127 is error",
			ctx:     context.Background(),
			res:     &command.CommandResult{ExitCode: 127, Stderr: "not found"},
			execErr: exitErr,
			wantErr: true,
		},
		{
			name:    "nil result with err is error",
			ctx:     context.Background(),
			res:     nil,
			execErr: exitErr,
			wantErr: true,
		},
		{
			name:    "exit 0 with err is error",
			ctx:     context.Background(),
			res:     &command.CommandResult{ExitCode: 0},
			execErr: exitErr,
			wantErr: true,
		},
		{
			name:    "canceled ctx with exit 1 is error",
			ctx:     canceledCtx,
			res:     &command.CommandResult{ExitCode: 1},
			execErr: exitErr,
			wantErr: true,
		},
		{
			name:    "exit 2 usage error is error",
			ctx:     context.Background(),
			res:     &command.CommandResult{ExitCode: 2},
			execErr: exitErr,
			wantErr: true,
		},
		{
			name:    "exit 137 killed is error",
			ctx:     context.Background(),
			res:     &command.CommandResult{ExitCode: 137},
			execErr: exitErr,
			wantErr: true,
		},
		{
			name:    "exit 1 with non-empty stderr is error",
			ctx:     context.Background(),
			res:     &command.CommandResult{ExitCode: 1, Stderr: "sudo: a password is required"},
			execErr: exitErr,
			wantErr: true,
		},
		{
			name:    "nil result without err is error",
			ctx:     context.Background(),
			res:     nil,
			wantErr: true,
		},
		{
			name:    "canceled ctx without err is error",
			ctx:     canceledCtx,
			res:     &command.CommandResult{ExitCode: 0},
			wantErr: true,
		},
		{
			name:    "non-zero exit code without err is error",
			ctx:     context.Background(),
			res:     &command.CommandResult{ExitCode: 1},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotCmd string
			client := mount.With(stubExecutor(func(_ context.Context, cmd string) (*command.CommandResult, error) {
				gotCmd = cmd
				return tc.res, tc.execErr
			}))

			mounted, err := client.IsMounted(tc.ctx, "/mnt/stage")
			assert.Equal(t, "mountpoint -q '/mnt/stage'", gotCmd)
			if tc.wantErr {
				require.Error(t, err)
				assert.False(t, mounted)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantMount, mounted)
		})
	}
}
