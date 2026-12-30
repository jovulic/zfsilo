package service_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	zfsilov1 "github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1"
	converterimpl "github.com/jovulic/zfsilo/app/internal/converter/impl"
	"github.com/jovulic/zfsilo/app/internal/database"
	"github.com/jovulic/zfsilo/app/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestHostServicePersistence(t *testing.T) {
	ctx := context.Background()
	db := openServiceTestDB(t)
	svc := service.NewHostService(db, &converterimpl.HostConverterImpl{})

	createResp, err := svc.CreateHost(ctx, connect.NewRequest(&zfsilov1.CreateHostRequest{
		Host: &zfsilov1.Host{
			Id:   "hst_local",
			Name: "hosts/hst_local",
			Connection: &zfsilov1.Host_Connection{
				Type: &zfsilov1.Host_Connection_Local_{
					Local: &zfsilov1.Host_Connection_Local{RunAsRoot: true},
				},
			},
			Role: &zfsilov1.Host_Role{
				Type: &zfsilov1.Host_Role_Server_{
					Server: &zfsilov1.Host_Role_Server{Endpoint: "give"},
				},
			},
			Ids: []string{"iqn.2006-01.org.linux-iscsi.give"},
			Key: "initial-key",
		},
	}))
	require.NoError(t, err)
	require.NotNil(t, createResp.Msg.Host.Connection.GetLocal())
	assert.True(t, createResp.Msg.Host.Connection.GetLocal().RunAsRoot)

	var rawKey string
	require.NoError(t, db.Raw("SELECT key FROM hosts WHERE id = ?", "hst_local").Scan(&rawKey).Error)
	assert.NotEqual(t, "initial-key", rawKey)

	createdTime := createResp.Msg.Host.CreateTime.AsTime()
	time.Sleep(10 * time.Millisecond)

	// Rotate key, then clear Key and Ids while preserving CreateTime and refreshing UpdateTime.
	updatePayload, err := structpb.NewStruct(map[string]any{
		"id":  "hst_local",
		"key": "updated-key",
	})
	require.NoError(t, err)
	updatedResp, err := svc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: updatePayload}))
	require.NoError(t, err)
	assert.Equal(t, "updated-key", updatedResp.Msg.Host.Key)
	assert.True(t, updatedResp.Msg.Host.CreateTime.AsTime().Equal(createdTime))
	assert.True(t, updatedResp.Msg.Host.UpdateTime.AsTime().After(createdTime))

	require.NoError(t, db.Raw("SELECT key FROM hosts WHERE id = ?", "hst_local").Scan(&rawKey).Error)
	assert.NotEqual(t, "updated-key", rawKey)

	clearPayload, err := structpb.NewStruct(map[string]any{
		"id":  "hst_local",
		"key": "",
		"ids": []any{},
	})
	require.NoError(t, err)
	clearedResp, err := svc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: clearPayload}))
	require.NoError(t, err)
	assert.Empty(t, clearedResp.Msg.Host.Key)
	assert.Empty(t, clearedResp.Msg.Host.Ids)

	var reloaded database.Host
	require.NoError(t, db.First(&reloaded, "id = ?", "hst_local").Error)
	assert.Empty(t, reloaded.Key)
	assert.Empty(t, reloaded.Identifiers)
	assert.True(t, reloaded.CreateTime.Equal(createdTime))

	// Missing PK update and delete return NotFound without inserting a row.
	missingPayload, err := structpb.NewStruct(map[string]any{"id": "hst_missing", "key": "nope"})
	require.NoError(t, err)
	_, err = svc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: missingPayload}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	var hostCount int64
	require.NoError(t, db.Model(&database.Host{}).Where("id = ?", "hst_missing").Count(&hostCount).Error)
	assert.Equal(t, int64(0), hostCount)

	_, err = svc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_missing"}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// DeleteHost enforces C-05 when referenced by a Volume.
	require.NoError(t, db.Create(&database.Volume{
		ID:            "vol_ref",
		Name:          "volumes/vol_ref",
		DatasetID:     "tank/vol_ref",
		CapacityBytes: 1024 * 1024,
		ServerHost:    "hosts/hst_local",
	}).Error)
	_, err = svc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_local"}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	require.NoError(t, db.Where("id = ?", "vol_ref").Delete(&database.Volume{}).Error)
	_, err = svc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_local"}))
	require.NoError(t, err)
}
