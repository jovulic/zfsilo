package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jovulic/zfsilo/app/internal/config"
	"github.com/jovulic/zfsilo/app/internal/database"
	slogctx "github.com/veqryn/slog-context"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

type App struct {
	server *http.Server
	db     *gorm.DB
	conf   config.Config
}

func NewApp(
	server *http.Server,
	db *gorm.DB,
	conf config.Config,
) *App {
	return &App{
		server: server,
		db:     db,
		conf:   conf,
	}
}

func (a *App) Sync(ctx context.Context) error {
	return SyncHosts(ctx, a.db, a.conf)
}

func SyncHosts(ctx context.Context, db *gorm.DB, conf config.Config) error {
	configHostIDs := make(map[string]struct{})

	for _, cfgHost := range conf.Hosts {
		id := cfgHost.ID
		configHostIDs[id] = struct{}{}

		role := database.HostRole{}
		switch cfgHost.Role {
		case "SERVER":
			role.Type = database.HostRoleTypeServer
			role.Server = &database.HostRoleServer{
				Endpoint: cfgHost.Endpoint,
			}
		case "CLIENT":
			role.Type = database.HostRoleTypeClient
			role.Client = &database.HostRoleClient{}
		}

		host := &database.Host{
			ID:          id,
			Name:        "hosts/" + id,
			Identifiers: datatypes.NewJSONSlice(cfgHost.IDs),
			Key:         string(cfgHost.Key),
			ByConfig:    true,
			Role:        datatypes.NewJSONType(role),
		}

		conn := database.HostConnection{
			Type: database.HostConnectionType(cfgHost.Connection.Type),
		}
		if cfgHost.Connection.Type == "REMOTE" {
			conn.Remote = &database.HostConnectionRemote{
				Address:   cfgHost.Connection.Remote.Address,
				Port:      int32(cfgHost.Connection.Remote.Port),
				Username:  cfgHost.Connection.Remote.Username,
				Password:  string(cfgHost.Connection.Remote.Password),
				RunAsRoot: cfgHost.Connection.Remote.RunAsRoot,
			}
		} else {
			conn.Local = &database.HostConnectionLocal{
				RunAsRoot: cfgHost.Connection.Local.RunAsRoot,
			}
		}
		host.Connection = datatypes.NewJSONType(conn)

		err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var existing database.Host
			err := tx.WithContext(ctx).Select("id").Where("id = ?", id).First(&existing).Error
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return tx.WithContext(ctx).Create(host).Error
				}
				return err
			}
			rows, err := gorm.G[*database.Host](tx).Select("*").Omit("create_time").Updates(ctx, host) //nolint:unqueryvet // GORM Select("*") includes zero-value fields in UPDATE.
			if err != nil {
				return err
			}
			if rows == 0 {
				return gorm.ErrRecordNotFound
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("failed to sync host %s: %w", id, err)
		}
	}

	// Delete hosts maintained by config that are no longer in config.
	var hostsToDelete []database.Host
	err := db.WithContext(ctx).Select("id", "name").Where("by_config = ?", true).Find(&hostsToDelete).Error
	if err != nil {
		return fmt.Errorf("failed to list hosts for deletion: %w", err)
	}

	for _, host := range hostsToDelete {
		if _, ok := configHostIDs[host.ID]; !ok {
			err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				// Check if referenced by volumes.
				var count int64
				if err := tx.WithContext(ctx).Model(&database.Volume{}).Where("server_host = ? OR client_host = ?", host.Name, host.Name).Count(&count).Error; err != nil {
					return fmt.Errorf("failed to check volume references for host %s: %w", host.ID, err)
				}
				if count > 0 {
					slogctx.Error(ctx, "host is missing from config but still referenced by volumes, skipping deletion", slog.String("hostId", host.ID))
					return nil
				}

				slogctx.Info(ctx, "deleting host no longer in config", slog.String("hostId", host.ID))
				if err := tx.WithContext(ctx).Where("id = ?", host.ID).Delete(&database.Host{}).Error; err != nil {
					return fmt.Errorf("failed to delete host %s: %w", host.ID, err)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
	}

	return nil
}
