#!/usr/bin/env bash
set -euo pipefail

out="${1:?usage: $0 <output file>}"
root="$(cd "$(dirname "$0")/.." && pwd)"
ui_notices="${root}/ui/dist/THIRD_PARTY_NOTICES.txt"
rule="$(printf '=%.0s' $(seq 78))"

if [ ! -f "${ui_notices}" ]; then
  echo "${ui_notices} is missing: build the UI first" >&2
  exit 1
fi

tmp="$(mktemp)"
trap 'rm -f "${tmp}"' EXIT

section() {
  printf '%s\n\n%s\n\n' "${rule}" "$1" >> "${tmp}"
}

append() {
  cat "$1" >> "${tmp}"
  printf '\n' >> "${tmp}"
}

cat > "${tmp}" <<HEADER
Ella MOCN includes the third-party software listed below. Each entry gives
the software's name, version and license, followed by its license and notice
files as distributed by its authors.
HEADER
printf '\n' >> "${tmp}"

goroot="$(go env GOROOT)"
section "Go $(go env GOVERSION | sed 's/^go//') standard library and runtime"
append "${goroot}/LICENSE"
append "${goroot}/PATENTS"

missing=()
while read -r path version dir; do
  mapfile -t files < <(find "${dir}" -maxdepth 1 -type f -iregex '.*/\(licen[cs]e\|copying\|notice\)[^/]*' | sort)
  if [ "${#files[@]}" -eq 0 ]; then
    missing+=("${path}@${version}")
    continue
  fi
  section "${path} ${version}"
  for f in "${files[@]}"; do
    append "${f}"
  done
done < <(cd "${root}" && go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/mocn | sort -u)

if [ "${#missing[@]}" -gt 0 ]; then
  echo "no license file in ${missing[*]}" >&2
  exit 1
fi

printf '%s\n\n' "${rule}" >> "${tmp}"
append "${ui_notices}"

chmod 0644 "${tmp}"
mv "${tmp}" "${out}"
trap - EXIT
