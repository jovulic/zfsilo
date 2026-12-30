package service_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jovulic/zfsilo/app/internal/config"
	"github.com/jovulic/zfsilo/app/internal/database"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var serviceTestDBCounter atomic.Int64

func openServiceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	id := serviceTestDBCounter.Add(1)
	name := fmt.Sprintf("%s_%d", strings.ReplaceAll(t.Name(), "/", "_"), id)

	var conf config.Config
	conf.Database.DSN = fmt.Sprintf("file:%s?mode=memory&cache=shared", name)
	conf.Database.EncryptionKey = "service-test-secret"

	db, err := database.WireDatabase(context.Background(), conf)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}
