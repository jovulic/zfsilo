package service

import (
	"context"

	"github.com/jovulic/zfsilo/app/internal/database"
	libcommand "github.com/jovulic/zfsilo/lib/command"
	"gorm.io/gorm"
)

func (s *VolumeService) GetExecutorForHostForTest(ctx context.Context, db *gorm.DB, hostID string) (libcommand.Executor, *database.Host, error) {
	return s.getExecutorForHost(ctx, db, hostID)
}

type KeyedLockForTest struct {
	inner *keyedLock
}

func NewKeyedLockForTest() *KeyedLockForTest {
	return &KeyedLockForTest{inner: newKeyedLock()}
}

func (l *KeyedLockForTest) Lock(ctx context.Context, key string) (func(), error) {
	return l.inner.lock(ctx, key)
}

func (l *KeyedLockForTest) Len() int {
	return l.inner.len()
}

func (c *HostCoordinator) AttachLenForTest() int {
	c.attachMu.Lock()
	defer c.attachMu.Unlock()
	return len(c.attach)
}

func (c *HostCoordinator) OSLockLenForTest() int {
	return c.osLocks.len()
}
