package service_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jovulic/zfsilo/app/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKeyedLock(t *testing.T) {
	t.Run("already canceled context does not insert into map", func(t *testing.T) {
		kl := service.NewKeyedLockForTest()
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := kl.Lock(canceledCtx, "vol_a")
		require.Error(t, err)
		assert.Equal(t, connect.CodeCanceled, connect.CodeOf(err))
		assert.Equal(t, 0, kl.Len())

		deadlineCtx, deadlineCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer deadlineCancel()
		_, err = kl.Lock(deadlineCtx, "vol_a")
		require.Error(t, err)
		assert.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err))
		assert.Equal(t, 0, kl.Len())
	})

	t.Run("serializes same key and allows distinct keys concurrently", func(t *testing.T) {
		kl := service.NewKeyedLockForTest()
		ctx := context.Background()

		unlockA, err := kl.Lock(ctx, "vol_a")
		require.NoError(t, err)

		// Distinct key acquires immediately while vol_a is held.
		unlockB, err := kl.Lock(ctx, "vol_b")
		require.NoError(t, err)
		unlockB()

		// Second caller on vol_a waits until unlockA is called.
		acquired := make(chan func(), 1)
		go func() {
			u, lockErr := kl.Lock(ctx, "vol_a")
			require.NoError(t, lockErr)
			acquired <- u
		}()

		select {
		case <-acquired:
			t.Fatal("second caller acquired lock before release")
		case <-time.After(30 * time.Millisecond):
		}

		unlockA()
		unlockA2 := <-acquired
		unlockA2()
		assert.Equal(t, 0, kl.Len())
	})

	t.Run("cancellation while waiting cleans up refs and returns context code", func(t *testing.T) {
		kl := service.NewKeyedLockForTest()
		unlock, err := kl.Lock(context.Background(), "vol_a")
		require.NoError(t, err)

		waitCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		_, err = kl.Lock(waitCtx, "vol_a")
		require.Error(t, err)
		assert.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err))

		cancelCtx, cancel2 := context.WithCancel(context.Background())
		errCh := make(chan error, 1)
		go func() {
			_, lockErr := kl.Lock(cancelCtx, "vol_a")
			errCh <- lockErr
		}()
		time.Sleep(15 * time.Millisecond)
		cancel2()
		err = <-errCh
		require.Error(t, err)
		assert.Equal(t, connect.CodeCanceled, connect.CodeOf(err))

		unlock()
		assert.Equal(t, 0, kl.Len())
	})

	t.Run("double unlock via sync.Once does not disturb next holder", func(t *testing.T) {
		kl := service.NewKeyedLockForTest()
		ctx := context.Background()

		unlock1, err := kl.Lock(ctx, "vol_a")
		require.NoError(t, err)
		unlock1()

		unlock2, err := kl.Lock(ctx, "vol_a")
		require.NoError(t, err)

		// Calling unlock1 again must be a no-op.
		unlock1()

		waitCtx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
		defer cancel()
		_, err = kl.Lock(waitCtx, "vol_a")
		require.Error(t, err)
		assert.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err))

		unlock2()
		assert.Equal(t, 0, kl.Len())
	})

	t.Run("concurrent release and cancel race leaves zero leaked entries", func(t *testing.T) {
		kl := service.NewKeyedLockForTest()
		var wg sync.WaitGroup
		for i := range 64 {
			wg.Add(1)
			go func(n int) {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(context.Background(), time.Duration(n%5+1)*time.Millisecond)
				defer cancel()
				unlock, err := kl.Lock(ctx, "hot_key")
				if err == nil {
					time.Sleep(time.Millisecond)
					unlock()
					unlock()
				}
			}(i)
		}
		wg.Wait()
		assert.Equal(t, 0, kl.Len())
	})
}

func TestHostCoordinator(t *testing.T) {
	t.Run("concurrent AcquireAttach and BeginDelete rejection", func(t *testing.T) {
		coord := service.NewHostCoordinator()
		ctx := context.Background()

		rel1, err := coord.AcquireAttach(ctx, "hosts/hst_take")
		require.NoError(t, err)
		rel2, err := coord.AcquireAttach(ctx, "hosts/hst_take")
		require.NoError(t, err)

		_, err = coord.BeginDelete("hosts/hst_take")
		require.Error(t, err)
		assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

		rel1()
		// Still one attach in flight.
		_, err = coord.BeginDelete("hosts/hst_take")
		require.Error(t, err)
		assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

		rel2()
		assert.Equal(t, 0, coord.AttachLenForTest())

		relDel, err := coord.BeginDelete("hosts/hst_take")
		require.NoError(t, err)
		// Second concurrent delete fails immediately.
		_, err = coord.BeginDelete("hosts/hst_take")
		require.Error(t, err)
		assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
		relDel()
		assert.Equal(t, 0, coord.AttachLenForTest())
	})

	t.Run("AcquireAttach waits while deleting is active and honors ctx", func(t *testing.T) {
		coord := service.NewHostCoordinator()

		relDel, err := coord.BeginDelete("hosts/hst_take")
		require.NoError(t, err)

		// Canceled waiter returns immediately without leaking.
		waitCtx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		_, err = coord.AcquireAttach(waitCtx, "hosts/hst_take")
		require.Error(t, err)
		assert.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err))

		var acquired atomic.Bool
		done := make(chan func(), 1)
		go func() {
			rel, attachErr := coord.AcquireAttach(context.Background(), "hosts/hst_take")
			require.NoError(t, attachErr)
			acquired.Store(true)
			done <- rel
		}()

		time.Sleep(25 * time.Millisecond)
		assert.False(t, acquired.Load())

		relDel()
		relAttach := <-done
		assert.True(t, acquired.Load())
		relAttach()
		assert.Equal(t, 0, coord.AttachLenForTest())
	})

	t.Run("LockHostOS sorts, deduplicates, and avoids deadlocks", func(t *testing.T) {
		coord := service.NewHostCoordinator()
		ctx := context.Background()

		// Duplicates and empty names do not self-deadlock.
		unlockDup, err := coord.LockHostOS(ctx, "", "hosts/a", "hosts/a")
		require.NoError(t, err)
		unlockDup()
		assert.Equal(t, 0, coord.OSLockLenForTest())

		// Opposite orders must not deadlock.
		var wg sync.WaitGroup
		for range 32 {
			wg.Add(2)
			go func() {
				defer wg.Done()
				u, lockErr := coord.LockHostOS(ctx, "hosts/b", "hosts/a")
				require.NoError(t, lockErr)
				u()
			}()
			go func() {
				defer wg.Done()
				u, lockErr := coord.LockHostOS(ctx, "hosts/a", "hosts/b")
				require.NoError(t, lockErr)
				u()
			}()
		}
		wg.Wait()
		assert.Equal(t, 0, coord.OSLockLenForTest())

		// Partial failure releases earlier locks cleanly.
		unlockB, err := coord.LockHostOS(ctx, "hosts/b")
		require.NoError(t, err)

		failCtx, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
		defer cancel()
		_, err = coord.LockHostOS(failCtx, "hosts/a", "hosts/b")
		require.Error(t, err)
		assert.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err))

		// hosts/a must have been released when hosts/b timed out.
		unlockA, err := coord.LockHostOS(ctx, "hosts/a")
		require.NoError(t, err)
		unlockA()
		unlockB()
		assert.Equal(t, 0, coord.OSLockLenForTest())
	})
}
