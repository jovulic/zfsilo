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
