#!/usr/bin/env bash
set -euo pipefail

dest="$(realpath -m "${1:?usage: $0 <install root>}")"
here="$(cd "$(dirname "$0")" && pwd)"
. "${here}/strongswan.env"

work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT

tarball="strongswan-${STRONGSWAN_VERSION}.tar.bz2"
curl -fsSL -o "${work}/${tarball}" "https://download.strongswan.org/${tarball}"
echo "${STRONGSWAN_SHA256}  ${work}/${tarball}" | sha256sum -c -
tar -xjf "${work}/${tarball}" -C "${work}"

cd "${work}/strongswan-${STRONGSWAN_VERSION}"
./configure \
  --prefix=/usr \
  --sysconfdir=/etc \
  --libexecdir=/usr/lib \
  --with-piddir="${STRONGSWAN_PIDDIR:-/run/charon}" \
  --with-systemdsystemunitdir=no \
  --disable-defaults \
  --enable-charon \
  --enable-ikev2 \
  --enable-swanctl \
  --enable-vici \
  --enable-openssl \
  --enable-ml \
  --enable-random \
  --enable-drbg \
  --enable-nonce \
  --enable-kdf \
  --enable-pem \
  --enable-pkcs1 \
  --enable-pkcs8 \
  --enable-x509 \
  --enable-revocation \
  --enable-constraints \
  --enable-pubkey \
  --enable-curl \
  --enable-ldap \
  --enable-kernel-netlink \
  --enable-socket-default
make -j"$(nproc)"
make install DESTDIR="${dest}"

rm -rf "${dest}/etc/strongswan.conf" "${dest}/etc/strongswan.d" "${dest}/etc/swanctl" "${dest}/usr/share/strongswan" "${dest}/usr/share/man"
find "${dest}/usr/lib/ipsec" -name '*.la' -delete
install -D -m 0644 /dev/null "${dest}/etc/strongswan.conf"
install -D -m 0644 COPYING "${dest}/usr/share/doc/strongswan/COPYING"
install -D -m 0644 LICENSE "${dest}/usr/share/doc/strongswan/LICENSE"
install -d -m 0750 "${dest}/run/charon"
