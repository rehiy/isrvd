package migrate

import (
	"context"
	"fmt"
	"strings"

	"isrvd/pkgs/cstore"
	"isrvd/pkgs/helper"
)

func v2027010204_upgrade_remote(ctx context.Context, store cstore.Store, settings DataSettings) error {
	aead, err := helper.NewSecretAEAD("isrvd-webssh", settings.DataSecret)
	if err != nil {
		return err
	}
	transform := func(rows []map[string]any) (bool, error) {
		changed := false
		for _, row := range rows {
			if row["protocol"] == "ssh" {
				delete(row, "protocol")
				changed = true
			}
			for _, field := range []string{"password", "privateKey"} {
				value, _ := row[field].(string)
				if value == "" || strings.HasPrefix(value, helper.SecretPrefix) {
					continue
				}
				sealed, err := helper.SealSecret(aead, value)
				if err != nil {
					return false, err
				}
				row[field] = sealed
				changed = true
			}
		}
		return changed, nil
	}
	for _, file := range []struct{ current, legacy string }{
		{"remote-host.yml", "webssh-host.yml"},
		{"remote-cred.yml", "webssh-cred.yml"},
	} {
		if err := dataFile(ctx, store, file.current, file.legacy, transform); err != nil {
			return fmt.Errorf("迁移 %s: %w", file.current, err)
		}
	}
	return nil
}
