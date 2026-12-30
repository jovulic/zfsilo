package database

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"

	"github.com/jovulic/zfsilo/lib/cryptoutil"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	cryptoPluginName = "zfsilo:crypto"
	minSaltBytes     = 16
)

type cryptoPlugin struct {
	key []byte
}

func (p *cryptoPlugin) Name() string {
	return cryptoPluginName
}

func (p *cryptoPlugin) Initialize(*gorm.DB) error {
	return nil
}

func encryptionKeyFromDB(tx *gorm.DB) []byte {
	if tx == nil || tx.Config == nil {
		return nil
	}
	p, ok := tx.Plugins[cryptoPluginName].(*cryptoPlugin)
	if !ok {
		return nil
	}
	return p.key
}

// InitCrypto configures field-level encryption once for db before concurrent
// queries begin. Passing an empty secret registers a disabled plugin so
// subsequent InitCrypto calls on the same *gorm.DB fail with ErrRegistered.
func InitCrypto(db *gorm.DB, secret string) error {
	if db == nil {
		return errors.New("database is nil")
	}
	if _, ok := db.Plugins[cryptoPluginName]; ok {
		return fmt.Errorf("crypto plugin already initialized: %w", gorm.ErrRegistered)
	}

	if secret == "" {
		return db.Use(&cryptoPlugin{})
	}

	var saltSetting SystemSetting
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(&SystemSetting{}); err != nil {
			return fmt.Errorf("failed to migrate system settings: %w", err)
		}

		err := tx.First(&saltSetting, "id = ?", SystemSettingEncryptionSalt).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("failed to fetch encryption salt: %w", err)
		}

		salt := make([]byte, minSaltBytes)
		if _, err := io.ReadFull(rand.Reader, salt); err != nil {
			return fmt.Errorf("failed to generate encryption salt: %w", err)
		}

		candidate := SystemSetting{
			ID:    SystemSettingEncryptionSalt,
			Value: salt,
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&candidate).Error; err != nil {
			return fmt.Errorf("failed to save encryption salt: %w", err)
		}

		var stored SystemSetting
		if err := tx.First(&stored, "id = ?", SystemSettingEncryptionSalt).Error; err != nil {
			return fmt.Errorf("failed to reload encryption salt: %w", err)
		}
		saltSetting = stored
		return nil
	})
	if err != nil {
		return err
	}

	if len(saltSetting.Value) < minSaltBytes {
		return fmt.Errorf("encryption salt must be at least %d bytes, got %d", minSaltBytes, len(saltSetting.Value))
	}

	derived := cryptoutil.NewKey([]byte(secret), saltSetting.Value)
	return db.Use(&cryptoPlugin{key: derived})
}

func encryptString(val string, key []byte) (string, error) {
	if len(key) == 0 {
		return val, nil
	}

	pt := []byte(val)
	ctBytes, err := cryptoutil.Encrypt(pt, key)
	if err != nil {
		return "", err
	}

	return base64.StdEncoding.EncodeToString(ctBytes), nil
}

func decryptString(val string, key []byte) (string, error) {
	if len(key) == 0 {
		return val, nil
	}

	ctBytes, err := base64.StdEncoding.DecodeString(val)
	if err != nil {
		return "", err
	}

	ptBytes, err := cryptoutil.Decrypt(ctBytes, key)
	if err != nil {
		return "", err
	}

	return string(ptBytes), nil
}
