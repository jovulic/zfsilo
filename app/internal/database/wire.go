package database

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/wire"
	"github.com/jovulic/zfsilo/app/internal/config"
	slogctx "github.com/veqryn/slog-context"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

var WireSet = wire.NewSet(
	WireDatabase,
)

type sqlitePragmaDefault struct {
	canonical    string
	alias        string
	defaultParam string
}

var defaultSQLitePragmas = []sqlitePragmaDefault{
	{canonical: "_busy_timeout", alias: "_timeout", defaultParam: "_busy_timeout=5000"},
	{canonical: "_journal_mode", alias: "_journal", defaultParam: "_journal_mode=WAL"},
	{canonical: "_txlock", defaultParam: "_txlock=immediate"},
	{canonical: "_foreign_keys", alias: "_fk", defaultParam: "_foreign_keys=on"},
}

func prepareSQLiteDSN(dsn string) (string, error) {
	if strings.TrimSpace(dsn) == "" {
		return "", errors.New("sqlite DSN must not be empty")
	}
	if strings.ContainsRune(dsn, '#') {
		return "", errors.New("sqlite DSN must not contain URI fragments")
	}

	pos := strings.IndexRune(dsn, '?')
	if pos == 0 {
		return "", errors.New("sqlite DSN must include a path before '?'")
	}

	base := dsn
	params := url.Values{}
	if pos > 0 {
		base = dsn[:pos]
		var err error
		params, err = url.ParseQuery(dsn[pos+1:])
		if err != nil {
			return "", fmt.Errorf("invalid sqlite DSN query parameters: %w", err)
		}
	}
	if strings.TrimSpace(base) == "" {
		return "", errors.New("sqlite DSN must include a non-empty path")
	}
	if strings.HasPrefix(strings.ToLower(base), "file:") && !strings.HasPrefix(base, "file:") {
		return "", errors.New("sqlite DSN file: URI prefix must be lowercase")
	}

	var missing []string
	for _, spec := range defaultSQLitePragmas {
		canonicalVals, hasCanonical := params[spec.canonical]
		var aliasVals []string
		hasAlias := false
		if spec.alias != "" {
			aliasVals, hasAlias = params[spec.alias]
		}
		if hasCanonical && hasAlias {
			return "", fmt.Errorf("sqlite DSN cannot specify both %s and %s", spec.canonical, spec.alias)
		}
		if len(canonicalVals) > 1 {
			return "", fmt.Errorf("sqlite DSN parameter %s must not be specified more than once", spec.canonical)
		}
		if len(aliasVals) > 1 {
			return "", fmt.Errorf("sqlite DSN parameter %s must not be specified more than once", spec.alias)
		}
		if hasCanonical {
			for _, v := range canonicalVals {
				if v == "" {
					return "", fmt.Errorf("sqlite DSN parameter %s must not be empty", spec.canonical)
				}
			}
		}
		if hasAlias {
			for _, v := range aliasVals {
				if v == "" {
					return "", fmt.Errorf("sqlite DSN parameter %s must not be empty", spec.alias)
				}
			}
		}
		if !hasCanonical && !hasAlias {
			missing = append(missing, spec.defaultParam)
		}
	}

	if len(missing) == 0 {
		return dsn, nil
	}

	sep := "&"
	switch {
	case pos == -1:
		sep = "?"
	case strings.HasSuffix(dsn, "?") || strings.HasSuffix(dsn, "&"):
		sep = ""
	}
	return dsn + sep + strings.Join(missing, "&"), nil
}

func isInMemorySQLiteDSN(dsn string) bool {
	base := dsn
	query := ""
	if pos := strings.IndexRune(dsn, '?'); pos >= 0 {
		base = dsn[:pos]
		query = dsn[pos+1:]
	}
	if base == ":memory:" || strings.HasPrefix(base, "file::memory:") {
		return true
	}
	if strings.HasPrefix(base, "file:") && query != "" {
		params, err := url.ParseQuery(query)
		if err == nil && strings.EqualFold(params.Get("mode"), "memory") {
			return true
		}
	}
	return false
}

func WireDatabase(
	ctx context.Context,
	config config.Config,
) (*gorm.DB, error) {
	preparedDSN, err := prepareSQLiteDSN(config.Database.DSN)
	if err != nil {
		return nil, fmt.Errorf("invalid database DSN: %w", err)
	}

	db, err := gorm.Open(sqlite.Open(preparedDSN), &gorm.Config{
		Logger: &SlogContextAdapter{
			SlowThreshold: 200 * time.Millisecond,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("failed to get underlying database handle: %w", err)
	}
	if isInMemorySQLiteDSN(preparedDSN) {
		sqlDB.SetMaxOpenConns(1)
	}

	if err := InitCrypto(db.WithContext(ctx), string(config.Database.EncryptionKey)); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("failed to init encryption: %w", err)
	}

	slogctx.Info(ctx, "running database automigrate")
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.AutoMigrate(&Volume{}, &Host{})
	}); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("failed to perform automigrate: %w", err)
	}

	return db, nil
}
