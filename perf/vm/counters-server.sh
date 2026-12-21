#!/usr/bin/env bash
mkdir -p /tmp/perf/ctr
for p in $(pgrep -f "^python3 -m http.server 9100"); do kill "$p"; done
for p in $(pgrep -f "^bash /tmp/perf/counters-loop"); do kill "$p"; done
cat > /tmp/perf/counters-loop <<LOOP
while true; do RAN_IP=$RAN_IP OP_IP=$OP_IP WAN_IP=${WAN_IP:-} bash /tmp/perf/counters.sh > /tmp/perf/ctr/c.tmp 2>/dev/null && mv /tmp/perf/ctr/c.tmp /tmp/perf/ctr/c.json; sleep 0.5; done
LOOP
(setsid nohup python3 -m http.server 9100 -d /tmp/perf/ctr > /dev/null 2>&1 < /dev/null &)
(setsid nohup bash /tmp/perf/counters-loop > /dev/null 2>&1 < /dev/null &)
sleep 2
cat /tmp/perf/ctr/c.json
