package converter_test

import (
	"encoding/json"
	"testing"
	"time"

	zfsilov1 "github.com/jovulic/zfsilo/api/gen/go/zfsilo/v1"
	"github.com/jovulic/zfsilo/app/internal/converter/iface"
	converter "github.com/jovulic/zfsilo/app/internal/converter/impl"
	"github.com/jovulic/zfsilo/app/internal/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/datatypes"
)

func TestVolumeConversion(t *testing.T) {
	converter := converter.VolumeConverterImpl{}

	createTime := time.Now().Add(-24 * time.Hour).UTC().Truncate(time.Second)
	updateTime := time.Now().UTC().Truncate(time.Second)

	dbVolume := &database.Volume{
		ID:            "vol-12345",
		Name:          "test-volume",
		DatasetID:     "ds-abcde",
		CreateTime:    createTime,
		UpdateTime:    updateTime,
		CapacityBytes: 1073741824,
		Sparse:        true,
		Mode:          database.VolumeModeBLOCK,
		Status:        database.VolumeStatusINITIAL,
		Transport: datatypes.NewJSONType(database.VolumeTransport{
			Type: database.VolumeTransportTypeISCSI,
		}),
		ServerHost:  "hosts/hst-server",
		ClientHost:  "hosts/hst-client",
		StagingPath: "/mnt/vol",
		TargetPaths: datatypes.JSONSlice[string]{"/var/lib/kubelet/pods/pod1/volumes/vol1"},
		Options: datatypes.NewJSONType(database.VolumeOptionList{
			{Key: "snap", Value: "true"},
			{Key: "atime", Value: "off"},
		}),
		Struct: datatypes.JSON(`{"key":"value","number":123}`),
	}

	expectedAPIVolume := &zfsilov1.Volume{
		Id:            "vol-12345",
		Name:          "test-volume",
		DatasetId:     "ds-abcde",
		CreateTime:    timestamppb.New(createTime),
		UpdateTime:    timestamppb.New(updateTime),
		CapacityBytes: 1073741824,
		Sparse:        proto.Bool(true),
		Mode:          zfsilov1.Volume_MODE_BLOCK,
		Status:        zfsilov1.Volume_STATUS_INITIAL,
		Transport:     zfsilov1.Volume_TRANSPORT_ISCSI.Enum(),
		ServerHost:    proto.String("hosts/hst-server"),
		ClientHost:    proto.String("hosts/hst-client"),
		StagingPath:   proto.String("/mnt/vol"),
		TargetPaths:   []string{"/var/lib/kubelet/pods/pod1/volumes/vol1"},
		Options: []*zfsilov1.Volume_Option{
			{Key: "snap", Value: "true"},
			{Key: "atime", Value: "off"},
		},
		Struct: &structpb.Struct{
			Fields: map[string]*structpb.Value{
				"key":    {Kind: &structpb.Value_StringValue{StringValue: "value"}},
				"number": {Kind: &structpb.Value_NumberValue{NumberValue: 123}},
			},
		},
	}

	t.Run("DB to API", func(t *testing.T) {
		// We ignore the generated top-level fields in the API struct for comparison.
		actualAPIVolume, err := converter.FromDBToAPI(dbVolume)
		require.NoError(t, err)

		// Using require stops the test immediately on failure.
		require.Equal(t, expectedAPIVolume.Id, actualAPIVolume.Id)
		require.Equal(t, expectedAPIVolume.Name, actualAPIVolume.Name)
		require.Equal(t, expectedAPIVolume.DatasetId, actualAPIVolume.DatasetId)
		require.Equal(t, expectedAPIVolume.CapacityBytes, actualAPIVolume.CapacityBytes)
		require.Equal(t, expectedAPIVolume.Sparse, actualAPIVolume.Sparse)
		require.Equal(t, expectedAPIVolume.Mode, actualAPIVolume.Mode)
		require.Equal(t, expectedAPIVolume.Status, actualAPIVolume.Status)
		require.Equal(t, *expectedAPIVolume.Transport, *actualAPIVolume.Transport)
		require.Equal(t, *expectedAPIVolume.ServerHost, *actualAPIVolume.ServerHost)
		require.Equal(t, *expectedAPIVolume.ClientHost, *actualAPIVolume.ClientHost)
		require.Equal(t, *expectedAPIVolume.StagingPath, *actualAPIVolume.StagingPath)
		require.Equal(t, expectedAPIVolume.TargetPaths, actualAPIVolume.TargetPaths)
		require.True(t, expectedAPIVolume.CreateTime.AsTime().Equal(actualAPIVolume.CreateTime.AsTime()))
		require.True(t, expectedAPIVolume.UpdateTime.AsTime().Equal(actualAPIVolume.UpdateTime.AsTime()))
		require.ElementsMatch(t, expectedAPIVolume.Options, actualAPIVolume.Options)
		require.Equal(t, expectedAPIVolume.Struct.Fields["key"].GetStringValue(), actualAPIVolume.Struct.Fields["key"].GetStringValue())
	})

	t.Run("API to DB", func(t *testing.T) {
		actualDBVolume, err := converter.FromAPIToDB(expectedAPIVolume)
		require.NoError(t, err)

		// Assert that the result matches the original DB object. This ensures the
		// mapping is perfectly symmetrical.
		require.Equal(t, dbVolume.ID, actualDBVolume.ID)
		require.Equal(t, dbVolume.Name, actualDBVolume.Name)
		require.Equal(t, dbVolume.DatasetID, actualDBVolume.DatasetID)
		require.Equal(t, dbVolume.CapacityBytes, actualDBVolume.CapacityBytes)
		require.Equal(t, dbVolume.Sparse, actualDBVolume.Sparse)
		require.Equal(t, dbVolume.Mode, actualDBVolume.Mode)
		require.Equal(t, dbVolume.Status, actualDBVolume.Status)
		require.Equal(t, dbVolume.Transport, actualDBVolume.Transport)
		require.Equal(t, dbVolume.ServerHost, actualDBVolume.ServerHost)
		require.Equal(t, dbVolume.ClientHost, actualDBVolume.ClientHost)
		require.Equal(t, dbVolume.StagingPath, actualDBVolume.StagingPath)
		require.Equal(t, dbVolume.TargetPaths, actualDBVolume.TargetPaths)

		// Timestamps can have timezone differences, so comparing them with Equal
		// is best.
		require.True(t, dbVolume.CreateTime.Equal(actualDBVolume.CreateTime))
		require.True(t, dbVolume.UpdateTime.Equal(actualDBVolume.UpdateTime))

		// Compare the JSON content by unmarshalling or comparing the raw bytes.
		require.JSONEq(t, string(dbVolume.Struct), string(actualDBVolume.Struct))
		require.Equal(t, dbVolume.Options, actualDBVolume.Options)
	})
}

func TestVolumeOptionalFieldsAndEdgeCases(t *testing.T) {
	conv := converter.VolumeConverterImpl{}

	t.Run("INITIAL volume maps empty optional fields and unset transport to nil while keeping Sparse", func(t *testing.T) {
		for _, sparse := range []bool{false, true} {
			for _, transport := range []database.VolumeTransport{
				{},
				{Type: database.VolumeTransportTypeUNSPECIFIED},
				{Type: "UNKNOWN_PROTO"},
			} {
				dbVol := &database.Volume{
					ID:        "vol_init",
					Name:      "volumes/vol_init",
					DatasetID: "tank/vol_init",
					Sparse:    sparse,
					Mode:      database.VolumeModeBLOCK,
					Status:    database.VolumeStatusINITIAL,
					Transport: datatypes.NewJSONType(transport),
				}

				apiVol, err := conv.FromDBToAPI(dbVol)
				require.NoError(t, err)
				assert.Nil(t, apiVol.Struct)
				assert.Nil(t, apiVol.ServerHost)
				assert.Nil(t, apiVol.ClientHost)
				assert.Nil(t, apiVol.StagingPath)
				assert.Nil(t, apiVol.Transport)
				require.NotNil(t, apiVol.Sparse)
				assert.Equal(t, sparse, *apiVol.Sparse)
			}
		}
	})

	t.Run("NVMEOF_TCP transport with nil nested pointer stays non-nil", func(t *testing.T) {
		dbVol := &database.Volume{
			ID:        "vol_nvme",
			Transport: datatypes.NewJSONType(database.VolumeTransport{Type: database.VolumeTransportTypeNVMEOF_TCP}),
		}

		apiVol, err := conv.FromDBToAPI(dbVol)
		require.NoError(t, err)
		require.NotNil(t, apiVol.Transport)
		assert.Equal(t, zfsilov1.Volume_TRANSPORT_NVMEOF_TCP, *apiVol.Transport)
	})

	t.Run("ConvertFromStructToJSON and ConvertFromJSONToStruct edge cases", func(t *testing.T) {
		raw, err := converteriface.ConvertFromStructToJSON(nil)
		require.NoError(t, err)
		assert.Nil(t, raw)

		for _, emptyInput := range []datatypes.JSON{nil, {}, []byte(""), []byte("  \n\t "), []byte("null"), []byte(" null ")} {
			got, err := converteriface.ConvertFromJSONToStruct(emptyInput)
			require.NoError(t, err)
			assert.Nil(t, got)
		}

		emptyObj, err := converteriface.ConvertFromJSONToStruct(datatypes.JSON(`{}`))
		require.NoError(t, err)
		require.NotNil(t, emptyObj)
		assert.Empty(t, emptyObj.Fields)

		emptyJSON, err := converteriface.ConvertFromStructToJSON(emptyObj)
		require.NoError(t, err)
		assert.JSONEq(t, `{}`, string(emptyJSON))

		populated, err := converteriface.ConvertFromJSONToStruct(datatypes.JSON(`{"a":"b"}`))
		require.NoError(t, err)
		require.NotNil(t, populated)
		assert.Equal(t, "b", populated.Fields["a"].GetStringValue())

		_, err = converteriface.ConvertFromJSONToStruct(datatypes.JSON(`{not-json`))
		require.Error(t, err)
	})

	t.Run("ConvertVolumeOptionsFromAPIToDB marshals nil empty and all-nil slices as []", func(t *testing.T) {
		cases := []struct {
			name   string
			source []*zfsilov1.Volume_Option
		}{
			{name: "nil slice", source: nil},
			{name: "empty slice", source: []*zfsilov1.Volume_Option{}},
			{name: "only nil elements", source: []*zfsilov1.Volume_Option{nil, nil}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got := converteriface.ConvertVolumeOptionsFromAPIToDB(tc.source)
				assert.NotNil(t, got.Data())
				assert.Empty(t, got.Data())

				encoded, err := json.Marshal(got)
				require.NoError(t, err)
				assert.Equal(t, "[]", string(encoded))
			})
		}

		mixed := converteriface.ConvertVolumeOptionsFromAPIToDB([]*zfsilov1.Volume_Option{nil, {Key: "compression", Value: "lz4"}, nil})
		assert.Equal(t, database.VolumeOptionList{{Key: "compression", Value: "lz4"}}, mixed.Data())
	})
}
