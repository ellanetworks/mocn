#!/usr/bin/env bash
set -uo pipefail
: "${MOCN:?}"
SIZE=$1; shift
OUT=/tmp/perf/results/$SIZE-${DIRECTION:-both}-$(date +%Y%m%dT%H%M%S).jsonl
mkdir -p /tmp/perf/results
base=(); [ "${LATENCY_BASELINE:-0}" = 1 ] && base=(--latency-baseline)
sudo timeout 900 python3 /tmp/perf/bench.py --gens /tmp/perf/gens.json --mocn "$MOCN" --direction "${DIRECTION:-both}" \
  --profile "$SIZE" --trial "${TRIAL:-10}" --latency-pps "${LATENCY_PPS:-0}" "${base[@]}" --rates "$@" 2>&1 | tee /tmp/perf/bench.log | grep "^{" > "$OUT"
[ -s "$OUT" ] || { tail -20 /tmp/perf/bench.log; exit 1; }
python3 - "$OUT" <<'PY'
import json, sys
best = None
print("offered Mpps/dir | MOCN in UL/DL | MOCN out UL/DL | Gbps out UL/DL | MOCN loss UL/DL | pre-MOCN miss UL/DL | e2e loss UL/DL | cores | result")
for line in open(sys.argv[1]):
    t = json.loads(line); e = t["mocn"]; T = t["elapsed"]
    ul, dl = e["op_tx"] / T / 1e6, e["ran_tx"] / T / 1e6
    print("%5.2f | %5.2f %5.2f | %5.2f %5.2f | %5.1f %5.1f | %.3f%% %.3f%% | %.3f%% %.3f%% | %.3f%% %.3f%% | %4.1f | %s" % (
        t["pps_offered_per_dir"] / 1e6, e["ran_rx"] / T / 1e6, e["op_rx"] / T / 1e6, ul, dl,
        ul * t["size"] * 8 / 1e3, dl * t["size"] * 8 / 1e3,
        t["mocn_ul_loss"] * 100, t["mocn_dl_loss"] * 100, t["nic_ul_miss"] * 100, t["nic_dl_miss"] * 100,
        t["e2e_ul_loss"] * 100, t["e2e_dl_loss"] * 100, t["mocn_cpu_cores"], "pass" if t["ok"] else "LOSS"))
    if t["ok"] and (best is None or ul + dl > best):
        best = ul + dl
    if t.get("lat_samples"):
        print("      latency us: avg %.1f p50 %s p99 %s max %s samples %d dropped %s" % (t["lat_avg_us"], t["lat_p50_us"], t["lat_p99_us"], t["lat_max_us"], t["lat_samples"], t["lat_dropped"]))
print("best passing total (UL+DL) Mpps:", "none" if best is None else "%.2f" % best)
print("raw:", sys.argv[1])
PY
