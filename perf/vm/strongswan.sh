#!/usr/bin/env bash
set -euo pipefail
[ -x /usr/lib/ipsec/charon ] && exit 0
sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq bzip2 pkg-config libssl-dev libcurl4-openssl-dev libldap-dev >/dev/null
sudo bash /tmp/perf/build.sh /tmp/perf/strongswan >/tmp/perf/strongswan-build.log 2>&1 || { tail -20 /tmp/perf/strongswan-build.log; exit 1; }
sudo cp -a /tmp/perf/strongswan/. /
sudo ldconfig
echo "strongswan $(/usr/lib/ipsec/charon --version 2>/dev/null | head -1)"
