#!/bin/bash
set -euo pipefail

if [ -n "${CORE_TESTER_SRC:-}" ]; then
	CORE_TESTER_SRC=$(realpath "$CORE_TESTER_SRC")
fi

cd "$(dirname "$0")"

OCUDU_TAG=$(./ocudu/tag.sh)
export OCUDU_TAG
export E2E_API_PORT=${E2E_API_PORT:-5032}
export E2E_API=http://127.0.0.1:$E2E_API_PORT
export E2E_CORE_API_PORT=${E2E_CORE_API_PORT:-5033}
export E2E_CORE_API=http://127.0.0.1:$E2E_CORE_API_PORT
export E2E_IMS_API_PORT=${E2E_IMS_API_PORT:-5034}
export E2E_IMS_API=http://127.0.0.1:$E2E_IMS_API_PORT
export E2E_PSAP_API_PORT=${E2E_PSAP_API_PORT:-5035}
export E2E_PSAP_API=http://127.0.0.1:$E2E_PSAP_API_PORT
artifacts=${E2E_ARTIFACTS:-$PWD/.artifacts}
core_tester_context=

finish() {
	local rc=$?
	rm -f "$artifacts/e2e.test"
	if [ -n "$core_tester_context" ]; then
		rm -rf "$core_tester_context"
	fi
	if [ "$rc" -ne 0 ]; then
		mkdir -p "$artifacts"
		docker compose ps -a || true
		for svc in mocn segw ella-core router open5gs-b open5gs-5g-b srsenb srsue srsenb-b srsue-b gnb srsue-5g gnb-b srsue-5g-b gnb-c srsue-5g-c ims psap core-tester; do
			docker compose logs --no-color "$svc" >"$artifacts/$svc.log" 2>&1 || true
		done
		docker compose cp open5gs-b:/var/log/open5gs "$artifacts/open5gs-b" >/dev/null 2>&1 || true
		docker compose cp open5gs-5g-b:/var/log/open5gs "$artifacts/open5gs-5g-b" >/dev/null 2>&1 || true
		docker compose exec -T mocn pkill -INT tcpdump >/dev/null 2>&1 || true
		sleep 1
		docker compose cp mocn:/data/sctp.pcap "$artifacts/sctp.pcap" >/dev/null 2>&1 || true
		echo "--- mocn"
		tail -n 200 "$artifacts/mocn.log" || true
		echo "--- ella-core"
		tail -n 200 "$artifacts/ella-core.log" || true
		echo "--- open5gs-b mme"
		tail -n 100 "$artifacts/open5gs-b/mme.log" || true
		echo "--- srsenb"
		tail -n 100 "$artifacts/srsenb.log" || true
		echo "--- open5gs-5g-b amf"
		tail -n 100 "$artifacts/open5gs-5g-b/amf.log" || true
		echo "--- gnb"
		tail -n 100 "$artifacts/gnb.log" || true
		echo "logs and S1/NG pcap in $artifacts"
	fi
	if [ -z "${E2E_KEEP:-}" ]; then
		docker compose down -v -t 1 --remove-orphans >/dev/null 2>&1 || true
	fi
	exit "$rc"
}
trap finish EXIT

mkdir -p "$artifacts"

if [ -n "${CORE_TESTER_SRC:-}" ]; then
	core_tester_context=$(mktemp -d)
	git -C "$CORE_TESTER_SRC" ls-files -z --cached --others --exclude-standard |
		rsync -a --from0 --files-from=- --ignore-missing-args "$CORE_TESTER_SRC/" "$core_tester_context/"
	export CORE_TESTER_CONTEXT=$core_tester_context
	export COMPOSE_FILE=compose.yaml:core-tester/local-src.yaml
fi

go run ./pkigen .pki file:///pki/ca.crl

docker compose pull --quiet --ignore-buildable --policy missing &
pull=$!

{ go vet -tags e2e . && go test -tags e2e -c -o "$artifacts/e2e.test" .; } &
compile=$!

docker compose build mocn
wait "$pull"
docker compose up -d --wait mocn segw ella-core router open5gs-b open5gs-5g-b
docker compose exec -d mocn tcpdump -i any -U -w /data/sctp.pcap sctp

wait "$compile"

args=()
for arg in "$@"; do
	case $arg in
	-test.* | [!-]*) args+=("$arg") ;;
	*) args+=("-test.${arg#-}") ;;
	esac
done

"$artifacts/e2e.test" -test.v -test.timeout 20m "${args[@]}"
