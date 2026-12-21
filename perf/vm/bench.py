import argparse, json, os, sys, time, struct, urllib.request
sys.path.insert(0, "/opt/v3.08/automation/trex_control_plane/interactive")
from trex.stl.api import *
from scapy.all import Ether, IP, UDP, Raw

LAT_PG = 7
OUTER_IP = 14
OUTER_UDP = OUTER_IP + 20
GTPU = OUTER_UDP + 8


def inner(size, ident=0):
    pkt = IP(src="10.45.0.1", dst="10.46.0.1", id=ident) / UDP(sport=9000, dport=9000, chksum=0)
    return bytes(pkt / Raw(b"\x00" * max(0, size - len(pkt))))


def gtpu_packet(s, size, sport, ident=0):
    raw = inner(size, ident)
    return Ether() / IP(src=s["local"], dst=s["peer"]) / UDP(sport=sport, dport=2152, chksum=0) / Raw(struct.pack("!BBHI", 0x30, 0xFF, len(raw), s["peer_teid"]) + raw)


def stream(sessions, size, pps):
    vm = STLScVmRaw([
        STLVmFlowVar("src", value_list=[s["local"] for s in sessions], size=4, op="inc", split_to_cores=False),
        STLVmFlowVar("teid", value_list=[s["peer_teid"] for s in sessions], size=4, op="inc", split_to_cores=False),
        STLVmFlowVar("sport", value_list=[10000 + i for i in range(len(sessions))], size=2, op="inc", split_to_cores=False),
        STLVmWrFlowVar("src", pkt_offset=OUTER_IP + 12),
        STLVmWrFlowVar("sport", pkt_offset=OUTER_UDP),
        STLVmWrFlowVar("teid", pkt_offset=GTPU + 4),
        STLVmFixIpv4(offset=OUTER_IP),
    ], cache_size=len(sessions))
    return STLStream(packet=STLPktBuilder(pkt=gtpu_packet(sessions[0], size, 10000), vm=vm), mode=STLTXCont(pps=pps))


def latency_stream(g, size, pps):
    if args.latency_baseline:
        pkt = Ether() / IP(src=g["ran_ip"], dst=g["op_ip"]) / UDP(sport=9001, dport=9001, chksum=0) / Raw(inner(size))
    else:
        pkt = gtpu_packet(g["ran"][0], size, 9999, 0xFFFF)
    return STLStream(packet=STLPktBuilder(pkt=pkt), mode=STLTXCont(pps=pps), flow_stats=STLFlowLatencyStats(pg_id=LAT_PG))


def percentile(hist, total, q):
    acc = 0
    for bucket in sorted(hist, key=float):
        acc += hist[bucket]
        if acc >= q * total:
            return float(bucket)
    return None


def mocn():
    return json.load(urllib.request.urlopen(args.mocn + "/c.json", timeout=5))


def trial(gens, pps, size, dur):
    for g in gens:
        c = g["client"]
        c.reset(ports=[0, 1])
        c.set_service_mode(ports=[0, 1], enabled=True)
        c.resolve(ports=[0, 1])
        c.set_service_mode(ports=[0, 1], enabled=False)
        if args.direction in ("both", "uplink"):
            c.add_streams(stream(g["ran"], size, pps / len(gens)), ports=[0])
        if args.latency_pps and g is gens[0]:
            c.add_streams(latency_stream(g, size, args.latency_pps), ports=[0])
        if args.direction in ("both", "downlink"):
            c.add_streams(stream(g["core"], size, pps / len(gens)), ports=[1])
        c.clear_stats()
    ports = {"both": [0, 1], "uplink": [0], "downlink": [1]}[args.direction]
    if args.latency_pps and args.direction == "downlink":
        ports = [0, 1]
    e0 = mocn()
    t0 = time.time()
    for g in gens:
        g["client"].start(ports=ports, force=True, core_mask=STLClient.CORE_MASK_PIN if len(ports) == 2 else STLClient.CORE_MASK_SPLIT)
    time.sleep(dur)
    for g in gens:
        g["client"].stop(ports=ports)
    elapsed = time.time() - t0
    e_stop = mocn()
    time.sleep(3)
    e1 = mocn()
    ul_tx = ul_rx = dl_tx = dl_rx = 0
    for g in gens:
        st = g["client"].get_stats()
        ul_tx += st[0]["opackets"]; ul_rx += st[1]["ipackets"]
        dl_tx += st[1]["opackets"]; dl_rx += st[0]["ipackets"]
    d = {k: e1[k] - e0[k] for k in e0}
    lat = {}
    if args.latency_pps:
        ls = gens[0]["client"].get_stats()["latency"].get(LAT_PG, {})
        hist = ls.get("latency", {}).get("histogram", {})
        n = sum(hist.values())
        lat = {"lat_avg_us": ls.get("latency", {}).get("average"), "lat_max_us": ls.get("latency", {}).get("total_max"), "lat_samples": n,
               "lat_p50_us": percentile(hist, n, 0.5) if n else None, "lat_p99_us": percentile(hist, n, 0.99) if n else None,
               "lat_dropped": ls.get("err_cntrs", {}).get("dropped")}
    r = {
        "pps_offered_per_dir": pps, "size": size, "generators": len(gens), "elapsed": elapsed,
        "ul_tx": ul_tx, "ul_rx": ul_rx, "dl_tx": dl_tx, "dl_rx": dl_rx, "mocn": d,
        "mocn_ul_loss": (d["ran_rx"] - d["op_tx"]) / max(d["ran_rx"], 1),
        "mocn_dl_loss": (d["op_rx"] - d["ran_tx"]) / max(d["op_rx"], 1),
        "nic_ul_miss": (ul_tx - d["ran_rx"]) / max(ul_tx, 1),
        "nic_dl_miss": (dl_tx - d["op_rx"]) / max(dl_tx, 1),
        "e2e_ul_loss": (ul_tx - ul_rx) / max(ul_tx, 1),
        "e2e_dl_loss": (dl_tx - dl_rx) / max(dl_tx, 1),
        **lat,
        "mocn_cpu_cores": e0["ncpu"] - (e_stop["cpu_idle_jiffies"] - e0["cpu_idle_jiffies"]) / os.sysconf("SC_CLK_TCK") / elapsed,
    }
    dirs = {"both": ["ul", "dl"], "uplink": ["ul"], "downlink": ["dl"]}[args.direction]
    r["ok"] = all(r["mocn_%s_loss" % x] < args.loss and r["nic_%s_miss" % x] < args.miss for x in dirs)
    print(json.dumps(r), flush=True)
    return r


ap = argparse.ArgumentParser()
ap.add_argument("--gens", required=True)
ap.add_argument("--sessions", default="/tmp/perf/sessions.json")
ap.add_argument("--mocn", required=True)
ap.add_argument("--direction", choices=["both", "uplink", "downlink"], default="both")
ap.add_argument("--profile", type=int, default=1456)
ap.add_argument("--trial", type=int, default=10)
ap.add_argument("--loss", type=float, default=1e-4)
ap.add_argument("--miss", type=float, default=1e-3)
ap.add_argument("--rates", type=float, nargs="+", required=True)
ap.add_argument("--latency-pps", type=float, default=0)
ap.add_argument("--latency-baseline", action="store_true")
args = ap.parse_args()

gens = json.load(open(args.gens))
sessions = json.load(open(args.sessions))
for g, s in zip(gens, sessions):
    g["ran"], g["core"] = s["ran"], s["core"]
    g["client"] = STLClient(server=g["server"])
    g["client"].connect()
    g["client"].acquire(ports=[0, 1], force=True)
for rate in args.rates:
    trial(gens, rate, args.profile, args.trial)
for g in gens:
    g["client"].disconnect()
