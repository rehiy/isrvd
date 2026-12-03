#!/bin/sh
set -e

. /usr/local/lib/isrvd/entrypoint-functions.sh

echo "=========================================="
echo "  isrvd  Slim                             "
echo "=========================================="

init_isrvd_config /data /etc/defaults/isrvd.yml
print_default_password_notice "$ISRVD_LOCAL_CONFIG"

echo "[init] Using ISRVD_CONFIG: $ISRVD_CONFIG"
echo "[init] Starting isrvd..."
exec /usr/local/bin/isrvd
