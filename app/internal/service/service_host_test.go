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
	svc := service.NewHostService(db, &converterimpl.HostConverterImpl{}, nil)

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

	var updatedDB database.Host
	require.NoError(t, db.First(&updatedDB, "id = ?", "hst_local").Error)
	assert.True(t, updatedResp.Msg.Host.UpdateTime.AsTime().Equal(updatedDB.UpdateTime))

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
	assert.True(t, clearedResp.Msg.Host.UpdateTime.AsTime().Equal(reloaded.UpdateTime))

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

	t.Run("UpdateHost preserves unrecognized raw Role and Connection JSON", func(t *testing.T) {
		rawRole := `{"type":"FUTURE_ROLE","future":{"x":1}}`
		rawConn := `{"type":"FUTURE_CONN","future":{"y":2}}`
		require.NoError(t, db.Create(&database.Host{
			ID:   "hst_future",
			Name: "hosts/hst_future",
			Key:  "old-key",
		}).Error)
		require.NoError(t, db.Exec("UPDATE hosts SET role = ?, connection = ? WHERE id = ?", rawRole, rawConn, "hst_future").Error)

		payload, err := structpb.NewStruct(map[string]any{
			"id":  "hst_future",
			"key": "new-key",
		})
		require.NoError(t, err)
		resp, err := svc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: payload}))
		require.NoError(t, err)
		assert.Equal(t, "new-key", resp.Msg.Host.Key)

		var gotRole, gotConn string
		require.NoError(t, db.Raw("SELECT role FROM hosts WHERE id = ?", "hst_future").Scan(&gotRole).Error)
		require.NoError(t, db.Raw("SELECT connection FROM hosts WHERE id = ?", "hst_future").Scan(&gotConn).Error)
		assert.Equal(t, rawRole, gotRole)
		assert.Equal(t, rawConn, gotConn)

		// A no-op update with no mutable fields leaves the row untouched.
		beforeNoop := resp.Msg.Host.UpdateTime.AsTime()
		time.Sleep(10 * time.Millisecond)
		noopPayload, err := structpb.NewStruct(map[string]any{"id": "hst_future"})
		require.NoError(t, err)
		noopResp, err := svc.UpdateHost(ctx, connect.NewRequest(&zfsilov1.UpdateHostRequest{Host: noopPayload}))
		require.NoError(t, err)
		assert.Equal(t, "new-key", noopResp.Msg.Host.Key)
		assert.True(t, noopResp.Msg.Host.UpdateTime.AsTime().Equal(beforeNoop))
		require.NoError(t, db.Raw("SELECT role FROM hosts WHERE id = ?", "hst_future").Scan(&gotRole).Error)
		require.NoError(t, db.Raw("SELECT connection FROM hosts WHERE id = ?", "hst_future").Scan(&gotConn).Error)
		assert.Equal(t, rawRole, gotRole)
		assert.Equal(t, rawConn, gotConn)
	})

	t.Run("DeleteHost succeeds when ciphertext is corrupt", func(t *testing.T) {
		require.NoError(t, db.Create(&database.Host{
			ID:   "hst_corrupt",
			Name: "hosts/hst_corrupt",
			Key:  "will-corrupt",
		}).Error)
		require.NoError(t, db.Exec(
			"UPDATE hosts SET key = ?, connection = ? WHERE id = ?",
			"not-valid-base64!!!",
			`{"type":"REMOTE","remote":{"password":"not-valid-base64!!!"}}`,
			"hst_corrupt",
		).Error)

		_, err := svc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_corrupt"}))
		require.NoError(t, err)

		var count int64
		require.NoError(t, db.Model(&database.Host{}).Where("id = ?", "hst_corrupt").Count(&count).Error)
		assert.Equal(t, int64(0), count)
	})

	t.Run("DeleteHost returns error and retains Host when volume reference count fails", func(t *testing.T) {
		subDB := openServiceTestDB(t)
		subSvc := service.NewHostService(subDB, &converterimpl.HostConverterImpl{}, nil)
		require.NoError(t, subDB.Create(&database.Host{
			ID:   "hst_keep",
			Name: "hosts/hst_keep",
			Key:  "keep-key",
		}).Error)
		require.NoError(t, subDB.Exec("DROP TABLE volumes").Error)

		_, err := subSvc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_keep"}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeInternal, connect.CodeOf(err))

		var count int64
		require.NoError(t, subDB.Model(&database.Host{}).Where("id = ?", "hst_keep").Count(&count).Error)
		assert.Equal(t, int64(1), count)
	})

	t.Run("DeleteHost rejects in-flight attach and blocks new attach during delete", func(t *testing.T) {
		subDB := openServiceTestDB(t)
		coord := service.NewHostCoordinator()
		subSvc := service.NewHostService(subDB, &converterimpl.HostConverterImpl{}, coord)
		require.NoError(t, subDB.Create(&database.Host{
			ID:   "hst_busy",
			Name: "hosts/hst_busy",
			Key:  "busy-key",
		}).Error)

		releaseAttach, err := coord.AcquireAttach(ctx, "hosts/hst_busy")
		require.NoError(t, err)

		_, err = subSvc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_busy"}))
		require.Error(t, err)
		assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

		releaseAttach()

		// Hold BeginDelete and verify AcquireAttach waits until released.
		releaseDel, err := coord.BeginDelete("hosts/hst_busy")
		require.NoError(t, err)

		attachDone := make(chan func(), 1)
		go func() {
			rel, attachErr := coord.AcquireAttach(ctx, "hosts/hst_busy")
			require.NoError(t, attachErr)
			attachDone <- rel
		}()

		select {
		case <-attachDone:
			t.Fatal("AcquireAttach succeeded while deleting was active")
		case <-time.After(25 * time.Millisecond):
		}

		releaseDel()
		rel := <-attachDone
		rel()

		_, err = subSvc.DeleteHost(ctx, connect.NewRequest(&zfsilov1.DeleteHostRequest{Id: "hst_busy"}))
		require.NoError(t, err)
	})
}
