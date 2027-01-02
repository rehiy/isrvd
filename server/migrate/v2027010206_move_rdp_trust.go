package migrate

import (
	"context"
	"encoding/hex"
	"strings"

	"isrvd/pkgs/cstore"
)

// v2027010206_move_rdp_trust 将管理员已核实的指纹移至证书信任记录。
func v2027010206_move_rdp_trust(ctx context.Context, store cstore.Store, _ DataSettings) error {
	return dataFile(ctx, store, "remote-host.yml", "", func(hosts []map[string]any) (bool, error) {
		pins := make(map[string]string)
		changed := false
		for _, host := range hosts {
			value, exists := host["certFingerprint"]
			if !exists {
				continue
			}
			delete(host, "certFingerprint")
			changed = true
			id, _ := host["id"].(string)
			addr, _ := host["addr"].(string)
			pin, _ := value.(string)
			pin = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(pin), ":", ""))
			if raw, err := hex.DecodeString(pin); err == nil && len(raw) == 32 && host["protocol"] == "rdp" && id != "" && addr != "" {
				pins[id+"@"+addr] = pin
			}
		}
		if len(pins) == 0 {
			return changed, nil
		}

		trustFile := cstore.NewTypedWith[map[string]map[string]string](store, "remote-rdp-trust.yml")
		trust, err := trustFile.Get(ctx)
		if err != nil {
			return false, err
		}
		if trust == nil {
			trust = make(map[string]map[string]string)
		}
		save := false
		for key, pin := range pins {
			if trust[key] == nil {
				trust[key] = make(map[string]string)
			}
			if trust[key][""] == "" {
				trust[key][""] = pin
				save = true
			}
		}
		if save {
			if err := trustFile.Set(ctx, trust); err != nil {
				return false, err
			}
		}
		return changed, nil
	})
}
