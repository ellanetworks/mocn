#!/usr/bin/env bash
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq sysstat curl jq python3 ethtool build-essential nftables
echo sctp > /etc/modules-load.d/sctp.conf
modprobe sctp
touch /var/lib/perf-boot-done
