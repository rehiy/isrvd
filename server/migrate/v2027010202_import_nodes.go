package migrate

import (
	"context"

	"isrvd/pkgs/cstore"
)

func v2027010202_import_nodes(ctx context.Context, store cstore.Store, _ DataSettings) error {
	return dataFile[[]map[string]any](ctx, store, "node-list.yml", "", nil)
}
