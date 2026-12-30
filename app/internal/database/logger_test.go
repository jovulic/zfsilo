package database_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/jovulic/zfsilo/app/internal/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	slogctx "github.com/veqryn/slog-context"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSlogContextAdapter_ParamsFilterAndTrace(t *testing.T) {
	t.Run("ParamsFilter strips bind values", func(t *testing.T) {
		adapter := &database.SlogContextAdapter{SlowThreshold: 200 * time.Millisecond}
		sql, params := adapter.ParamsFilter(context.Background(), "INSERT INTO system_settings VALUES (?, ?)", "encryption_salt", []byte("secret-salt"))
		assert.Equal(t, "INSERT INTO system_settings VALUES (?, ?)", sql)
		assert.Nil(t, params)
	})

	t.Run("GORM trace never logs bind values", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
		ctx := slogctx.NewCtx(context.Background(), logger)

		db, err := gorm.Open(sqlite.Open("file:logger_filter_test?mode=memory&cache=shared"), &gorm.Config{
			Logger: &database.SlogContextAdapter{SlowThreshold: 200 * time.Millisecond},
		})
		require.NoError(t, err)
		sqlDB, err := db.DB()
		require.NoError(t, err)
		sqlDB.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = sqlDB.Close() })

		require.NoError(t, db.WithContext(ctx).AutoMigrate(&database.Host{}))
		require.NoError(t, db.WithContext(ctx).Create(&database.Host{
			ID:  "hst_log_test",
			Key: "super-sensitive-plaintext-key",
		}).Error)

		logged := buf.String()
		assert.Contains(t, logged, "INSERT INTO")
		assert.NotContains(t, logged, "super-sensitive-plaintext-key")
		assert.NotContains(t, logged, "hst_log_test")
	})

	t.Run("Trace skips fc only on disabled DEBUG normal query", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
		ctx := slogctx.NewCtx(context.Background(), logger)
		adapter := &database.SlogContextAdapter{SlowThreshold: 50 * time.Millisecond}

		called := false
		adapter.Trace(ctx, time.Now(), func() (string, int64) {
			called = true
			return "SELECT 1", 1
		}, nil)
		assert.False(t, called, "fc must not run for normal query when DEBUG is disabled")
		assert.Empty(t, buf.String())

		// RecordNotFound is also skipped when DEBUG is disabled and fast.
		adapter.Trace(ctx, time.Now(), func() (string, int64) {
			called = true
			return "SELECT 1", 0
		}, gorm.ErrRecordNotFound)
		assert.False(t, called)

		// Non-ErrRecordNotFound error invokes fc and logs sql.
		adapter.Trace(ctx, time.Now(), func() (string, int64) {
			called = true
			return "UPDATE hosts SET key = ?", 0
		}, errors.New("boom"))
		assert.True(t, called)
		assert.Contains(t, buf.String(), "UPDATE hosts SET key = ?")

		// Slow query warning invokes fc and logs sql even when DEBUG is disabled.
		buf.Reset()
		called = false
		adapter.Trace(ctx, time.Now().Add(-100*time.Millisecond), func() (string, int64) {
			called = true
			return "SELECT id FROM volumes", 3
		}, nil)
		assert.True(t, called)
		assert.Contains(t, buf.String(), "SELECT id FROM volumes")
	})
}
