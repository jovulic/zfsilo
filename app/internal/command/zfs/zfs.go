// Package zfs contains lib/command wrappers for executing and working with ZFS.
package zfs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jovulic/zfsilo/lib/command"
)

// ZFS provides an interface for interacting with ZFS.
type ZFS struct {
	executor command.Executor
}

// With creates a new ZFS instance.
func With(executor command.Executor) ZFS {
	return ZFS{
		executor: executor,
	}
}

// CreateVolumeArguments represents the arguments for creating a ZFS volume.
type CreateVolumeArguments struct {
	Name    string
	Size    uint64
	Options map[string]string
	Sparse  bool
}

// CreateVolume creates a new ZFS volume.
//
// zfs create [-p] [-o property=value]... -V <size> <volume>.
func (z ZFS) CreateVolume(ctx context.Context, args CreateVolumeArguments) error {
	var cmd strings.Builder
	cmd.WriteString("zfs create")

	if args.Sparse {
		cmd.WriteString(" -s")
	}

	if len(args.Options) > 0 {
		for key, value := range args.Options {
			fmt.Fprintf(&cmd, " -o %s=%s", key, value)
		}
	}

	fmt.Fprintf(&cmd, " -V %d %s", args.Size, args.Name)

	_, err := z.retryOnBusy(ctx, func() (*command.CommandResult, error) {
		result, err := z.executor.Exec(ctx, cmd.String())
		if err != nil {
			stderr := ""
			if result != nil {
				stderr = result.Stderr
			}
			return result, fmt.Errorf("failed to create volume '%s': %w, stderr: %s", args.Name, err, stderr)
		}
		return result, nil
	})

	return err
}

// DestroyVolumeArguments represents the arguments for destroying a ZFS volume.
type DestroyVolumeArguments struct {
	Name string
}

// DestroyVolume destroys a ZFS volume.
//
// zfs destroy [-r] <volume>.
func (z ZFS) DestroyVolume(ctx context.Context, args DestroyVolumeArguments) error {
	var cmd strings.Builder
	cmd.WriteString("zfs destroy")

	fmt.Fprintf(&cmd, " %s", args.Name)

	_, err := z.retryOnBusy(ctx, func() (*command.CommandResult, error) {
		result, err := z.executor.Exec(ctx, cmd.String())
		if err != nil {
			if result != nil && strings.Contains(result.Stderr, "dataset does not exist") {
				return result, nil
			}
			stderr := ""
			if result != nil {
				stderr = result.Stderr
			}
			return result, fmt.Errorf("failed to destroy volume '%s': %w, stderr: %s", args.Name, err, stderr)
		}
		return result, nil
	})

	return err
}

// VolumeExistsArguments represents the arguments for checking if a ZFS volume exists.
type VolumeExistsArguments struct {
	Name string
}

// VolumeExists checks if a ZFS volume exists.
func (z ZFS) VolumeExists(ctx context.Context, args VolumeExistsArguments) (bool, error) {
	// Use an unpiped `zfs list -H -o name -- '<name>'` query so shell pipelines
	// cannot mask `zfs` failures or cancelations behind `grep`.
	cmd := fmt.Sprintf("zfs list -H -o name -- '%s'", args.Name)
	res, err := z.executor.Exec(ctx, cmd)
	if err != nil {
		if ctx.Err() == nil && res != nil && res.ExitCode == 1 && strings.Contains(res.Stderr, "dataset does not exist") {
			return false, nil
		}
		stderr := ""
		if res != nil {
			stderr = res.Stderr
		}
		return false, fmt.Errorf("failed to check zfs volume '%s': %w, stderr: %s", args.Name, err, stderr)
	}
	if res == nil {
		return false, fmt.Errorf("failed to check zfs volume '%s': nil result", args.Name)
	}
	if ctx.Err() != nil {
		return false, fmt.Errorf("failed to check zfs volume '%s': %w", args.Name, ctx.Err())
	}
	if res.ExitCode != 0 {
		return false, fmt.Errorf("failed to check zfs volume '%s': unexpected exit code %d, stderr: %s", args.Name, res.ExitCode, res.Stderr)
	}
	return true, nil
}

// SetPropertyArguments represents the arguments for setting a ZFS property.
type SetPropertyArguments struct {
	Name          string
	PropertyKey   string
	PropertyValue string
}

// SetProperty sets a property on a ZFS dataset.
//
// zfs set <property>=<value> <dataset>.
func (z ZFS) SetProperty(ctx context.Context, args SetPropertyArguments) error {
	cmd := fmt.Sprintf("zfs set '%s'='%s' '%s'", args.PropertyKey, args.PropertyValue, args.Name)

	_, err := z.retryOnBusy(ctx, func() (*command.CommandResult, error) {
		result, err := z.executor.Exec(ctx, cmd)
		if err != nil {
			stderr := ""
			if result != nil {
				stderr = result.Stderr
			}
			return result, fmt.Errorf("failed to set property '%s' on '%s': %w, stderr: %s", args.PropertyKey, args.Name, err, stderr)
		}
		return result, nil
	})

	return err
}

// GetPropertyArguments represents the arguments for getting a ZFS property.
type GetPropertyArguments struct {
	Name        string
	PropertyKey string
}

// GetProperty gets a property from a ZFS dataset.
//
// zfs get -Hp -o value <property> <dataset>.
func (z ZFS) GetProperty(ctx context.Context, args GetPropertyArguments) (string, error) {
	cmd := fmt.Sprintf("zfs get -Hp -o value '%s' '%s'", args.PropertyKey, args.Name)

	result, err := z.executor.Exec(ctx, cmd)
	if err != nil {
		if result != nil {
			stderr := strings.ReplaceAll(result.Stderr, "\n", "")
			if strings.Contains(stderr, "dataset does not exist") {
				return "", fmt.Errorf("dataset does not exist: %s", stderr)
			}
			if strings.Contains(stderr, "dataset is busy") {
				return "", fmt.Errorf("dataset is busy: %s", stderr)
			}
			return "", fmt.Errorf("failed to get property '%s' on '%s': %w, stderr: %s", args.PropertyKey, args.Name, err, result.Stderr)
		}
		return "", fmt.Errorf("failed to execute command: %w", err)
	}

	valueString := strings.TrimRight(result.Stdout, "\n")
	if valueString == "-" {
		return "", fmt.Errorf("property not set")
	}

	return valueString, nil
}

func (z ZFS) retryOnBusy(ctx context.Context, fn func() (*command.CommandResult, error)) (*command.CommandResult, error) {
	var res *command.CommandResult
	var err error
	for range 5 {
		res, err = fn()
		if err == nil {
			return res, nil
		}

		if !strings.Contains(err.Error(), "dataset is busy") && (res == nil || !strings.Contains(res.Stderr, "dataset is busy")) {
			return res, err
		}

		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(time.Second):
			// retry
		}
	}
	return res, err
}
