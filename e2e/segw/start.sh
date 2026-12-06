#!/bin/sh
set -eu

mkdir -p /run/charon
/usr/lib/ipsec/charon &
charon=$!

for _ in $(seq 50); do
	[ -S /run/charon/charon.vici ] && break
	sleep 0.1
done

swanctl --load-all --file /swanctl.conf
wait "$charon"
