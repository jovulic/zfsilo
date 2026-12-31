package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"connectrpc.com/connect"
)

func contextToConnectError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, err)
	}
	return connect.NewError(connect.CodeCanceled, err)
}

type keyedLockEntry struct {
	ch   chan struct{}
	refs int
}

type keyedLock struct {
	mu    sync.Mutex
	locks map[string]*keyedLockEntry
}

func newKeyedLock() *keyedLock {
	return &keyedLock{
		locks: make(map[string]*keyedLockEntry),
	}
}

func (l *keyedLock) lock(ctx context.Context, key string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, contextToConnectError(err)
	}

	l.mu.Lock()
	entry, ok := l.locks[key]
	if !ok {
		entry = &keyedLockEntry{
			ch: make(chan struct{}, 1),
		}
		l.locks[key] = entry
	}
	entry.refs++
	l.mu.Unlock()

	releaseRef := func(drain bool) {
		l.mu.Lock()
		if drain {
			<-entry.ch
		}
		entry.refs--
		if entry.refs == 0 && l.locks[key] == entry {
			delete(l.locks, key)
		}
		l.mu.Unlock()
	}

	select {
	case entry.ch <- struct{}{}:
		if err := ctx.Err(); err != nil {
			releaseRef(true)
			return nil, contextToConnectError(err)
		}
		var once sync.Once
		return func() {
			once.Do(func() {
				releaseRef(true)
			})
		}, nil
	case <-ctx.Done():
		releaseRef(false)
		return nil, contextToConnectError(ctx.Err())
	}
}

func (l *keyedLock) len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.locks)
}

type hostAttachState struct {
	inFlight int
	deleting bool
	deleteCh chan struct{}
}

// HostCoordinator coordinates in-flight Host attachment guards against Host
// deletion and provides deadlock-free lexicographically ordered host OS locks.
type HostCoordinator struct {
	attachMu sync.Mutex
	attach   map[string]*hostAttachState
	osLocks  *keyedLock
}

// NewHostCoordinator creates a new HostCoordinator.
func NewHostCoordinator() *HostCoordinator {
	return &HostCoordinator{
		attach:  make(map[string]*hostAttachState),
		osLocks: newKeyedLock(),
	}
}

// BeginDelete marks hostName as deleting and returns a release function to be
// deferred around the deletion transaction. It fails immediately with
// CodeFailedPrecondition if any attachment operation is in flight or another
// deletion is already active for hostName.
func (c *HostCoordinator) BeginDelete(hostName string) (func(), error) {
	c.attachMu.Lock()
	state := c.attach[hostName]
	if state != nil && (state.inFlight > 0 || state.deleting) {
		c.attachMu.Unlock()
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("host %s has in-flight volume operations", hostName))
	}
	if state == nil {
		state = &hostAttachState{}
		c.attach[hostName] = state
	}
	ch := make(chan struct{})
	state.deleting = true
	state.deleteCh = ch
	c.attachMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			c.attachMu.Lock()
			state.deleting = false
			state.deleteCh = nil
			close(ch)
			if state.inFlight == 0 && !state.deleting && c.attach[hostName] == state {
				delete(c.attach, hostName)
			}
			c.attachMu.Unlock()
		})
	}, nil
}

// AcquireAttach registers an in-flight volume attachment against hostName,
// waiting while a deletion transaction is active (honoring ctx).
func (c *HostCoordinator) AcquireAttach(ctx context.Context, hostName string) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, contextToConnectError(err)
		}

		c.attachMu.Lock()
		state := c.attach[hostName]
		if state != nil && state.deleting {
			waitCh := state.deleteCh
			c.attachMu.Unlock()
			select {
			case <-waitCh:
				continue
			case <-ctx.Done():
				return nil, contextToConnectError(ctx.Err())
			}
		}
		if state == nil {
			state = &hostAttachState{}
			c.attach[hostName] = state
		}
		state.inFlight++
		c.attachMu.Unlock()

		var once sync.Once
		return func() {
			once.Do(func() {
				c.attachMu.Lock()
				state.inFlight--
				if state.inFlight == 0 && !state.deleting && c.attach[hostName] == state {
					delete(c.attach, hostName)
				}
				c.attachMu.Unlock()
			})
		}, nil
	}
}

// LockHostOS acquires per-host OS locks in deduplicated lexicographical order.
func (c *HostCoordinator) LockHostOS(ctx context.Context, hostNames ...string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, contextToConnectError(err)
	}

	names := make([]string, 0, len(hostNames))
	for _, name := range hostNames {
		if name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return func() {}, nil
	}

	slices.Sort(names)
	names = slices.Compact(names)

	unlocks := make([]func(), 0, len(names))
	for _, name := range names {
		unlock, err := c.osLocks.lock(ctx, name)
		if err != nil {
			for i := len(unlocks) - 1; i >= 0; i-- {
				unlocks[i]()
			}
			return nil, err
		}
		unlocks = append(unlocks, unlock)
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			for i := len(unlocks) - 1; i >= 0; i-- {
				unlocks[i]()
			}
		})
	}, nil
}
