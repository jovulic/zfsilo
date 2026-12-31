package database

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/jovulic/zfsilo/app/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPrepareSQLiteDSN(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr string
	}{
		{
			name:  "plain file path",
			input: "/var/lib/zfsilo/state.db",
			want:  "/var/lib/zfsilo/state.db?_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate&_foreign_keys=on",
		},
		{
			name:  "bare memory",
			input: ":memory:",
			want:  ":memory:?_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate&_foreign_keys=on",
		},
		{
			name:  "memory with query",
			input: ":memory:?cache=shared",
			want:  ":memory:?cache=shared&_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate&_foreign_keys=on",
		},
		{
			name:  "file memory with query",
			input: "file::memory:?cache=shared",
			want:  "file::memory:?cache=shared&_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate&_foreign_keys=on",
		},
		{
			name:    "uppercase FILE memory rejected",
			input:   "FILE::MEMORY:",
			wantErr: "file: URI prefix must be lowercase",
		},
		{
			name:    "uppercase FILE mode memory rejected",
			input:   "FILE:mydb?mode=memory",
			wantErr: "file: URI prefix must be lowercase",
		},
		{
			name:  "trailing question mark",
			input: "app.db?",
			want:  "app.db?_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate&_foreign_keys=on",
		},
		{
			name:  "trailing ampersand",
			input: "app.db?cache=shared&",
			want:  "app.db?cache=shared&_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate&_foreign_keys=on",
		},
		{
			name:  "caller canonical params preserved verbatim",
			input: "app.db?_foreign_keys=off&_busy_timeout=1234&_journal_mode=DELETE&_txlock=deferred",
			want:  "app.db?_foreign_keys=off&_busy_timeout=1234&_journal_mode=DELETE&_txlock=deferred",
		},
		{
			name:  "caller alias params preserved verbatim",
			input: "app.db?_fk=0&_timeout=999&_journal=TRUNCATE",
			want:  "app.db?_fk=0&_timeout=999&_journal=TRUNCATE&_txlock=immediate",
		},
		{
			name:    "empty",
			input:   "",
			wantErr: "must not be empty",
		},
		{
			name:    "whitespace only",
			input:   "   ",
			wantErr: "must not be empty",
		},
		{
			name:    "leading question mark",
			input:   "?_busy_timeout=1000",
			wantErr: "path before '?'",
		},
		{
			name:    "whitespace path before query",
			input:   "   ?_busy_timeout=1000",
			wantErr: "non-empty path",
		},
		{
			name:    "malformed query encoding",
			input:   "app.db?foo=%ZZ",
			wantErr: "invalid sqlite DSN query",
		},
		{
			name:    "fragment URI rejected",
			input:   "file:app.db#frag",
			wantErr: "must not contain URI fragments",
		},
		{
			name:    "empty _foreign_keys rejected",
			input:   "app.db?_foreign_keys=",
			wantErr: "_foreign_keys must not be empty",
		},
		{
			name:    "empty _fk rejected",
			input:   "app.db?_fk=",
			wantErr: "_fk must not be empty",
		},
		{
			name:    "empty _journal_mode rejected",
			input:   "app.db?_journal_mode=",
			wantErr: "_journal_mode must not be empty",
		},
		{
			name:    "empty _journal rejected",
			input:   "app.db?_journal=",
			wantErr: "_journal must not be empty",
		},
		{
			name:    "empty _busy_timeout rejected",
			input:   "app.db?_busy_timeout=",
			wantErr: "_busy_timeout must not be empty",
		},
		{
			name:    "empty _timeout rejected",
			input:   "app.db?_timeout=",
			wantErr: "_timeout must not be empty",
		},
		{
			name:    "empty _txlock rejected",
			input:   "app.db?_txlock=",
			wantErr: "_txlock must not be empty",
		},
		{
			name:    "conflicting canonical and alias rejected",
			input:   "app.db?_foreign_keys=on&_fk=off",
			wantErr: "cannot specify both _foreign_keys and _fk",
		},
		{
			name:    "duplicate canonical _foreign_keys rejected",
			input:   "app.db?_foreign_keys=off&_foreign_keys=on",
			wantErr: "_foreign_keys must not be specified more than once",
		},
		{
			name:    "duplicate alias _fk rejected",
			input:   "app.db?_fk=0&_fk=1",
			wantErr: "_fk must not be specified more than once",
		},
		{
			name:    "duplicate _txlock rejected",
			input:   "app.db?_txlock=deferred&_txlock=immediate",
			wantErr: "_txlock must not be specified more than once",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := prepareSQLiteDSN(tc.input)
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestIsInMemorySQLiteDSN(t *testing.T) {
	tests := []struct {
		dsn  string
		want bool
	}{
		{":memory:", true},
		{":memory:?cache=shared", true},
		{"file::memory:?cache=shared", true},
		{"FILE::MEMORY:?_busy_timeout=5000", false},
		{"app.db?mode=memory", false},
		{"file:mydb?mode=memory&cache=shared", true},
		{"file:mydb?mode=MEMORY", true},
		{"/tmp/mode=memory.db", false},
		{"/var/lib/zfsilo/state.db?_journal_mode=WAL", false},
	}

	for _, tc := range tests {
		t.Run(tc.dsn, func(t *testing.T) {
			assert.Equal(t, tc.want, isInMemorySQLiteDSN(tc.dsn))
		})
	}
}

func TestWireDatabasePragmasAndPool(t *testing.T) {
	ctx := context.Background()

	t.Run("file-backed defaults and concurrent short writes", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "state.db")
		var conf config.Config
		conf.Database.DSN = dbPath
		conf.Database.EncryptionKey = "test-key"

		db, err := WireDatabase(ctx, conf)
		require.NoError(t, err)
		sqlDB, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { _ = sqlDB.Close() })

		var journalMode string
		var busyTimeout, foreignKeys int
		require.NoError(t, db.Raw("PRAGMA journal_mode").Scan(&journalMode).Error)
		require.NoError(t, db.Raw("PRAGMA busy_timeout").Scan(&busyTimeout).Error)
		require.NoError(t, db.Raw("PRAGMA foreign_keys").Scan(&foreignKeys).Error)
		assert.Equal(t, "wal", journalMode)
		assert.Equal(t, 5000, busyTimeout)
		assert.Equal(t, 1, foreignKeys)

		// Verify BEGIN IMMEDIATE: hold a read-only transaction on db and confirm a
		// second handle with a short busy_timeout hits database is locked.
		db2, err := gorm.Open(sqlite.Open(dbPath+"?_busy_timeout=50&_txlock=immediate"), &gorm.Config{})
		require.NoError(t, err)
		sqlDB2, err := db2.DB()
		require.NoError(t, err)
		t.Cleanup(func() { _ = sqlDB2.Close() })

		err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var count int64
			require.NoError(t, tx.Model(&Host{}).Count(&count).Error)

			writeErr := db2.WithContext(ctx).Transaction(func(tx2 *gorm.DB) error {
				return tx2.Create(&Host{ID: "hst_blocked"}).Error
			})
			require.Error(t, writeErr)
			assert.Contains(t, writeErr.Error(), "database is locked")
			return nil
		})
		require.NoError(t, err)

		// Verify concurrent short DB-only writes succeed without SQLITE_BUSY.
		const writers = 8
		var wg sync.WaitGroup
		errCh := make(chan error, writers)
		for i := range writers {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				errCh <- db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
					return tx.Create(&Host{ID: "hst_conc_" + string(rune('a'+idx))}).Error
				})
			}(i)
		}
		wg.Wait()
		close(errCh)
		for wErr := range errCh {
			require.NoError(t, wErr)
		}
	})

	t.Run("caller overrides reflected in live PRAGMAs", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "override.db")
		var conf config.Config
		conf.Database.DSN = dbPath + "?_timeout=10000&_journal=DELETE&_fk=off"
		conf.Database.EncryptionKey = "test-key"

		db, err := WireDatabase(ctx, conf)
		require.NoError(t, err)
		sqlDB, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { _ = sqlDB.Close() })

		var journalMode string
		var busyTimeout, foreignKeys int
		require.NoError(t, db.Raw("PRAGMA journal_mode").Scan(&journalMode).Error)
		require.NoError(t, db.Raw("PRAGMA busy_timeout").Scan(&busyTimeout).Error)
		require.NoError(t, db.Raw("PRAGMA foreign_keys").Scan(&foreignKeys).Error)
		assert.Equal(t, "delete", journalMode)
		assert.Equal(t, 10000, busyTimeout)
		assert.Equal(t, 0, foreignKeys)
	})

	t.Run("in-memory DSN caps MaxOpenConns to 1 without creating disk files", func(t *testing.T) {
		for _, dsn := range []string{
			"file::memory:?cache=shared",
			"file:mem_nodisk?mode=memory&cache=shared",
		} {
			t.Run(dsn, func(t *testing.T) {
				t.Chdir(t.TempDir())

				var conf config.Config
				conf.Database.DSN = dsn
				conf.Database.EncryptionKey = "test-key"

				db, err := WireDatabase(ctx, conf)
				require.NoError(t, err)
				sqlDB, err := db.DB()
				require.NoError(t, err)
				t.Cleanup(func() { _ = sqlDB.Close() })

				assert.Equal(t, 1, sqlDB.Stats().MaxOpenConnections)
				entries, err := os.ReadDir(".")
				require.NoError(t, err)
				assert.Empty(t, entries)
			})
		}
	})
}

func TestWireDatabaseBusyRetryAndCancellation(t *testing.T) {
	t.Run("isSQLiteBusyError classifies transient SQLite lock messages", func(t *testing.T) {
		assert.True(t, isSQLiteBusyError(errors.New("database is locked")))
		assert.True(t, isSQLiteBusyError(errors.New("Database Table Is Locked")))
		assert.True(t, isSQLiteBusyError(errors.New("SQLite error: database is busy")))
		assert.False(t, isSQLiteBusyError(nil))
		assert.False(t, isSQLiteBusyError(errors.New("permission denied")))
	})

	t.Run("WireDatabase returns context.Canceled immediately on canceled ctx", func(t *testing.T) {
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()

		var conf config.Config
		conf.Database.DSN = filepath.Join(t.TempDir(), "canceled.db")
		conf.Database.EncryptionKey = "test-key"

		db, err := WireDatabase(canceledCtx, conf)
		assert.Nil(t, db)
		require.ErrorIs(t, err, context.Canceled)
	})
}
