package migrate

import (
	"context"

	"isrvd/pkgs/cstore"
)

func v2027010203_upgrade_cron(ctx context.Context, store cstore.Store, _ DataSettings) error {
	return dataFile(ctx, store, "cron-list.yml", "cron.yml", func(rows []map[string]any) (bool, error) {
		changed := false
		for _, row := range rows {
			if row["type"] != "DOCKER" {
				continue
			}
			container, _ := row["container"].(string)
			image, _ := row["image"].(string)
			switch {
			case container != "":
				row["type"] = "DOCKER_CTR"
			case image != "":
				row["type"] = "DOCKER_TMP"
			default:
				continue
			}
			changed = true
		}
		return changed, nil
	})
}
