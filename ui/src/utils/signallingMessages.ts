import { radioPath } from "@/queries/radios";
import type {
  SignallingMessage,
  SignallingMessageLeg,
} from "@/queries/signalling_messages";
import { NGAP_MESSAGE_TYPES, S1AP_MESSAGE_TYPES } from "@/utils/messageTypes";
import { operatorPath } from "@/utils/operators";

export type PeerKind = "radio" | "operator" | "mocn";

export interface Peer {
  kind: PeerKind;
  label: string;
  to?: string;
}

export const MOCN: Peer = { kind: "mocn", label: "Ella MOCN" };

export const peerOf = (leg: SignallingMessageLeg): Peer => {
  if (leg.side === "radio") {
    return {
      kind: "radio",
      label: leg.radio_name ?? leg.radio ?? leg.remote_address,
      to: leg.radio ? radioPath(leg.radio) : undefined,
    };
  }
  return {
    kind: "operator",
    label: leg.operator ?? leg.remote_address,
    to: leg.operator ? operatorPath(leg.operator) : undefined,
  };
};

const unique = (peers: Peer[]): Peer[] => {
  const seen = new Set<string>();
  return peers.filter((p) => {
    const key = `${p.kind}|${p.to ?? ""}|${p.label}`;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
};

const relayed = (m: SignallingMessage) =>
  m.legs.filter((l) => l.message_type === m.message_type);

const sideOf = (m: SignallingMessage, side: "radio" | "core"): Peer[] => {
  if (m.side === side) return [peerOf(m)];
  if (m.direction === "sent") return [MOCN];
  const legs = relayed(m).filter((l) => l.side === side);
  return legs.length > 0
    ? unique(legs.map(peerOf)).sort((a, b) =>
        a.label.localeCompare(b.label, undefined, { numeric: true }),
      )
    : [MOCN];
};

export const radiosOf = (m: SignallingMessage): Peer[] => sideOf(m, "radio");

export const operatorsOf = (m: SignallingMessage): Peer[] => sideOf(m, "core");

export type Flow = "uplink" | "downlink";

export const flowOf = (m: SignallingMessage): Flow =>
  (m.side === "radio") === (m.direction === "received") ? "uplink" : "downlink";

const ROLE: Record<SignallingMessageLeg["side"], [string, string]> = {
  radio: ["Radio", "Radios"],
  core: ["Operator", "Operators"],
};

export interface LegGroup {
  title: string;
  legs: SignallingMessageLeg[];
}

const groupKey = (leg: SignallingMessageLeg) =>
  leg.raw ? `${leg.side}|${leg.direction}|${leg.raw}` : `leg|${leg.id}`;

const groupTitle = (leg: SignallingMessageLeg, count: number): string => {
  const role = ROLE[leg.side][count > 1 ? 1 : 0];
  const name = count > 1 ? `${role} (${count})` : role;
  return leg.direction === "received" ? `${name} → MOCN` : `MOCN → ${name}`;
};

export const legGroups = (legs: SignallingMessageLeg[]): LegGroup[] => {
  const groups = new Map<string, SignallingMessageLeg[]>();
  for (const leg of legs) {
    const key = groupKey(leg);
    const group = groups.get(key);
    if (group) group.push(leg);
    else groups.set(key, [leg]);
  }
  const titled = [...groups.values()].map((g) => ({
    title: groupTitle(g[0], g.length),
    legs: g,
  }));
  const seen = new Map<string, number>();
  return titled.map((g) => {
    if (titled.filter((x) => x.title === g.title).length === 1) return g;
    const n = (seen.get(g.title) ?? 0) + 1;
    seen.set(g.title, n);
    return { ...g, title: `${g.title} ${n}` };
  });
};

export const FLOW_FILTERS: Record<
  Flow,
  { label: string; side: "radio" | "core" }
> = {
  uplink: { label: "Radio → Operator", side: "radio" },
  downlink: { label: "Operator → Radio", side: "core" },
};

export const MESSAGE_TYPES_BY_PROTOCOL: Record<string, string[]> = {
  S1AP: S1AP_MESSAGE_TYPES,
  NGAP: NGAP_MESSAGE_TYPES,
};

const S1AP_SET = new Set(S1AP_MESSAGE_TYPES);
const NGAP_SET = new Set(NGAP_MESSAGE_TYPES);

export const ALL_MESSAGE_TYPES = [
  ...new Set([...S1AP_MESSAGE_TYPES, ...NGAP_MESSAGE_TYPES]),
].sort((a, b) => a.localeCompare(b));

export const messageTypeProtocol = (messageType: string): string => {
  const s1 = S1AP_SET.has(messageType);
  const ng = NGAP_SET.has(messageType);
  if (s1 === ng) return "";
  return s1 ? "S1AP" : "NGAP";
};
