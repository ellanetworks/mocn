import type { AllowlistEntry } from "@/queries/radio_allowlist";
import type { PLMN, RANNodeType } from "@/queries/operators";
import type { Radio, RadioAdmission, RadioIdentity } from "@/queries/radios";
import {
  canonicalAddress,
  ENB_ID_BITS,
  formatGlobalENBID,
  formatGlobalGNBID,
  formatPLMN,
  isIPAddress,
} from "@/utils/operators";

export const ADMISSION_LABELS: Record<RadioAdmission, string> = {
  allowed: "Allowed",
  any_radio: "Any radio",
  not_listed: "Not listed",
  address_not_allowed: "Address not allowed",
  plmn_not_allowed: "PLMN not allowed",
  tac_not_allowed: "TAC not allowed",
};

export const ADMISSION_HELP =
  "The allowlist entry that matches the radio: Allowed (its own entry) or Any radio. When none matches, why it is refused.";

const hex = (id: number, bits: number) =>
  id.toString(16).padStart(Math.ceil(bits / 4), "0");

const ENB_ID_PREFIXES = {
  macro: "MacroeNB-",
  home: "HomeeNB-",
  short_macro: "SMacroeNB-",
  long_macro: "LMacroeNB-",
} as const;

export const globalIDRef = (radio: RadioIdentity) => {
  if (radio.global_enb_id) {
    const { plmn, enb_id_type, enb_id } = radio.global_enb_id;
    return `eNB:${formatPLMN(plmn)}:${ENB_ID_PREFIXES[enb_id_type]}${hex(enb_id, ENB_ID_BITS[enb_id_type])}`;
  }
  if (radio.global_gnb_id) {
    const { plmn, gnb_id, bit_length } = radio.global_gnb_id;
    return `gNB:${formatPLMN(plmn)}:${hex(gnb_id, bit_length)}@${bit_length}`;
  }
  return undefined;
};

export const ANY_RADIO_LABEL = "Any radio";

export const formatEntryID = (
  entry: Pick<RadioIdentity, "global_enb_id" | "global_gnb_id"> & {
    any_radio?: boolean;
  },
) => {
  if (entry.any_radio) return ANY_RADIO_LABEL;
  if (entry.global_enb_id) return formatGlobalENBID(entry.global_enb_id);
  if (entry.global_gnb_id) return formatGlobalGNBID(entry.global_gnb_id);
  return "";
};

const isConnected = (radio: Radio) => radio.state !== "setup_failed";

export const connectedByAnyRadio = (radios: Radio[]) =>
  radios.filter((r) => isConnected(r) && r.admission === "any_radio");

export const connectedRadio = (radios: Radio[], ref: string) =>
  radios.find((r) => isConnected(r) && r.ref === ref);

export const radioPLMNs = (radio: Radio): PLMN[] => {
  const seen = new Map<string, PLMN>();
  for (const ta of radio.supported_tas) {
    for (const { plmn } of ta.broadcast_plmns) {
      seen.set(formatPLMN(plmn), { mcc: plmn.mcc, mnc: plmn.mnc });
    }
  }
  return [...seen.values()];
};

export const radioTACs = (radio: Radio) => [
  ...new Set(radio.supported_tas.map((ta) => ta.tac.toLowerCase())),
];

const prefixLength = (address: string) => (address.includes(":") ? 128 : 32);

export const canonicalPrefix = (text: string) => {
  const [address, length] = text.trim().split("/");
  const canonical = canonicalAddress(address);
  return length === undefined ? canonical : `${canonical}/${Number(length)}`;
};

export const isAddressOrPrefix = (text: string) => {
  const parts = text.trim().split("/");
  if (parts.length > 2 || !isIPAddress(parts[0])) return false;
  if (parts.length === 1) return true;
  return (
    /^\d{1,3}$/.test(parts[1]) &&
    Number(parts[1]) <= prefixLength(canonicalAddress(parts[0]))
  );
};

interface Network {
  v6: boolean;
  bits: bigint;
  length: number;
}

const ipv6Bits = (address: string) => {
  const [head, tail] = address.includes("::")
    ? address.split("::")
    : [address, undefined];
  const left = head ? head.split(":") : [];
  const right = tail ? tail.split(":") : [];
  const groups =
    tail === undefined
      ? left
      : [...left, ...Array(8 - left.length - right.length).fill("0"), ...right];
  return groups.reduce(
    (acc, group) => (acc << 16n) | BigInt(parseInt(group || "0", 16)),
    0n,
  );
};

const network = (text: string): Network | undefined => {
  if (!isAddressOrPrefix(text)) return undefined;
  const [address, length] = canonicalPrefix(text).split("/");
  const v6 = address.includes(":");
  const bits = v6
    ? ipv6Bits(address)
    : address
        .split(".")
        .reduce((acc, octet) => (acc << 8n) | BigInt(Number(octet)), 0n);
  const max = v6 ? 128 : 32;
  return { v6, bits, length: length === undefined ? max : Number(length) };
};

const mask = (bits: bigint, length: number, max: number) =>
  (bits >> BigInt(max - length)) << BigInt(max - length);

const maxLength = (n: Network) => (n.v6 ? 128 : 32);

export const hasHostBits = (text: string) => {
  const n = network(text);
  return n !== undefined && mask(n.bits, n.length, maxLength(n)) !== n.bits;
};

export const overlaps = (a: string, b: string) => {
  const x = network(a);
  const y = network(b);
  if (!x || !y || x.v6 !== y.v6) return false;
  const length = Math.min(x.length, y.length);
  return (
    mask(x.bits, length, maxLength(x)) === mask(y.bits, length, maxLength(y))
  );
};

export const MAX_ALLOWED_ADDRESSES = 16;

const MAX_ENB_TAC = 0xffff;

export const tacError = (tac: string, type: RANNodeType) => {
  if (tac === "") return undefined;
  if (!/^[0-9a-fA-F]{6}$/.test(tac)) return "6 hex digits";
  if (type === "eNB" && parseInt(tac, 16) > MAX_ENB_TAC) {
    return "At most 00ffff for an eNB";
  }
  return undefined;
};

export const union = (a: string[], b: string[], key = (s: string) => s) => {
  const seen = new Set(a.map(key));
  return [...a, ...b.filter((s) => !seen.has(key(s)) && seen.add(key(s)))];
};

export const unionPLMNs = (a: PLMN[], b: PLMN[]) => {
  const seen = new Set(a.map(formatPLMN));
  return [
    ...a,
    ...b.filter((p) => !seen.has(formatPLMN(p)) && seen.add(formatPLMN(p))),
  ];
};

export const radioEntry = (radio: Radio): Omit<AllowlistEntry, "ref"> => ({
  any_radio: false,
  type: radio.type,
  global_enb_id: radio.global_enb_id,
  global_gnb_id: radio.global_gnb_id,
  addresses: radio.tnl_addresses.map(canonicalAddress),
  plmns: radioPLMNs(radio),
  tacs: radioTACs(radio),
});

export const mergeRadio = (
  entry: AllowlistEntry,
  radio: Radio,
): AllowlistEntry => ({
  ...entry,
  addresses:
    entry.addresses.length === 0
      ? []
      : [
          ...entry.addresses,
          ...radio.tnl_addresses
            .map(canonicalAddress)
            .filter((a) => !entry.addresses.some((e) => overlaps(e, a))),
        ],
  plmns:
    entry.plmns.length === 0 ? [] : unionPLMNs(entry.plmns, radioPLMNs(radio)),
  tacs:
    entry.tacs.length === 0
      ? []
      : union(entry.tacs, radioTACs(radio), (t) => t.toLowerCase()),
});
