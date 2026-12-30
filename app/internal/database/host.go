package database

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
)

type HostConnectionType string

const (
	HostConnectionTypeLocal  HostConnectionType = "LOCAL"
	HostConnectionTypeRemote HostConnectionType = "REMOTE"
)

type HostConnectionLocal struct {
	RunAsRoot bool `json:"runAsRoot"`
}

type HostConnectionRemote struct {
	Address   string `json:"address"`
	Port      int32  `json:"port"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	RunAsRoot bool   `json:"runAsRoot"`
}

type HostConnection struct {
	Type   HostConnectionType    `json:"type"`
	Local  *HostConnectionLocal  `json:"local,omitempty"`
	Remote *HostConnectionRemote `json:"remote,omitempty"`
}

type HostRoleType string

const (
	HostRoleTypeServer HostRoleType = "SERVER"
	HostRoleTypeClient HostRoleType = "CLIENT"
)

type HostRoleServer struct {
	Endpoint string `json:"endpoint"`
}

type HostRoleClient struct{}

type HostRole struct {
	Type   HostRoleType    `json:"type"`
	Server *HostRoleServer `json:"server,omitempty"`
	Client *HostRoleClient `json:"client,omitempty"`
}

type Host struct {
	CreateTime  time.Time `gorm:"autoCreateTime"`
	UpdateTime  time.Time `gorm:"autoUpdateTime"`
	ID          string    `gorm:"primaryKey"`
	Name        string
	Role        datatypes.JSONType[HostRole]
	Connection  datatypes.JSONType[HostConnection]
	Identifiers datatypes.JSONSlice[string]
	Key         string
	ByConfig    bool
}

// BeforeSave encrypts sensitive fields before persistence. If the subsequent
// SQLite write fails, GORM skips AfterSave and the in-memory Host fields remain
// encrypted, so callers must discard the struct on write errors.
func (h *Host) BeforeSave(tx *gorm.DB) error {
	return h.process(tx, true)
}

func (h *Host) AfterSave(tx *gorm.DB) error {
	return h.process(tx, false)
}

func (h *Host) AfterFind(tx *gorm.DB) error {
	return h.process(tx, false)
}

func (h *Host) IQN() (string, error) {
	for _, id := range h.Identifiers {
		if strings.HasPrefix(id, "iqn.") {
			return id, nil
		}
	}
	return "", errors.New("no iqn defined")
}

func (h *Host) NQN() (string, error) {
	for _, id := range h.Identifiers {
		if strings.HasPrefix(id, "nqn.") {
			return id, nil
		}
	}
	return "", errors.New("no nqn defined")
}

func (h *Host) VolumeIQN(volumeID string) (string, error) {
	iqn, err := h.IQN()
	if err != nil {
		return "", err
	}
	value := fmt.Sprintf("%s:%s", iqn, volumeID)
	return h.sanitize(value), nil
}

func (h *Host) VolumeNQN(volumeID string) (string, error) {
	nqn, err := h.NQN()
	if err != nil {
		return "", err
	}
	value := fmt.Sprintf("%s:%s", nqn, volumeID)
	return h.sanitize(value), nil
}

func (h *Host) process(tx *gorm.DB, encrypt bool) error {
	key := encryptionKeyFromDB(tx)
	if len(key) == 0 {
		return nil
	}

	fn := decryptString
	if encrypt {
		fn = encryptString
	}

	var err error
	newKey := h.Key
	if h.Key != "" {
		newKey, err = fn(h.Key, key)
		if err != nil {
			return err
		}
	}

	conn := h.Connection.Data()
	remoteModified := false
	var newRemotePassword string
	if conn.Remote != nil && conn.Remote.Password != "" {
		newRemotePassword, err = fn(conn.Remote.Password, key)
		if err != nil {
			return err
		}
		remoteModified = true
	}

	h.Key = newKey
	if remoteModified {
		remote := *conn.Remote
		remote.Password = newRemotePassword
		conn.Remote = &remote
		h.Connection = datatypes.NewJSONType(conn)
	}

	return nil
}

func (h *Host) sanitize(val string) string {
	val = strings.ToLower(val)
	val = strings.ReplaceAll(val, "_", "-")
	return val
}
