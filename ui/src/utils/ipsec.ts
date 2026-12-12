import type {
  IPsec,
  IPsecAuth,
  IPsecReason,
  KeyExchange,
} from "@/queries/operators";
import {
  addressRow,
  type AddressRow,
  canonicalAddress,
  isIPAddress,
} from "@/utils/operators";

export const MAX_OPERATOR_NETWORKS = 16;

export const IPSEC_REASONS: Record<IPsecReason, string> = {
  no_answer: "The SeGW does not answer",
  resolve_failed: "The SeGW address does not resolve",
  auth_failed: "Authentication failed",
  certificate_invalid: "A certificate is not valid",
  certificate_missing: "No certificate is installed",
  proposal_rejected: "No algorithms in common with the SeGW",
  config_invalid: "The settings cannot be applied on this host",
  other: "Connection failed",
};

export const IPSEC_STATUS_HELP =
  "Up: the tunnel to the SeGW carries all operator networks. Connecting: Ella MOCN is setting it up. Down: the last attempt failed; Ella MOCN tries again. Unavailable: Ella MOCN cannot reach its IPsec daemon.";

export const KEY_EXCHANGES: Record<KeyExchange, string> = {
  "ml-kem-768": "ML-KEM-768",
  "ml-kem-1024": "ML-KEM-1024",
};

export const PSK_MIN = 16;

export const PSK_MAX = 256;

export interface IPsecForm {
  segwAddress: string;
  segwID: string;
  localID: string;
  auth: IPsecAuth;
  operatorCA: string;
  psk: string;
  pskSet: boolean;
  innerIPv4: string;
  innerIPv6: string;
  networks: AddressRow[];
  additionalKE: KeyExchange | "";
}

export const ipsecForm = (ipsec?: IPsec): IPsecForm => {
  const inner = ipsec?.inner_addresses ?? [];
  return {
    segwAddress: ipsec?.segw.address ?? "",
    segwID: ipsec?.segw.id ?? "",
    localID: ipsec?.local_id ?? "",
    auth: ipsec?.auth ?? "certificate",
    operatorCA: ipsec?.operator_ca ?? "",
    psk: "",
    pskSet: ipsec?.psk_set ?? false,
    innerIPv4: inner.find((a) => !a.includes(":")) ?? "",
    innerIPv6: inner.find((a) => a.includes(":")) ?? "",
    networks: (ipsec?.operator_networks.length
      ? ipsec.operator_networks
      : [""]
    ).map(addressRow),
    additionalKE: ipsec?.additional_key_exchange ?? "",
  };
};

const FQDN =
  /^(?=.{1,253}$)([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/i;

const isIPv4 = (a: string) => isIPAddress(a) && !a.includes(":");

const isIPv6 = (a: string) => isIPAddress(a) && a.includes(":");

export const segwAddressError = (address: string) => {
  const a = address.trim();
  return a === "" || isIPAddress(a) || FQDN.test(a)
    ? undefined
    : "An IP address or an FQDN";
};

export const innerError = (address: string, version: 4 | 6) => {
  const a = address.trim();
  if (a === "") return undefined;
  return (version === 4 ? isIPv4(a) : isIPv6(a))
    ? undefined
    : `Not an IPv${version} address`;
};

const prefixVersion = (network: string): 4 | 6 | undefined => {
  const [address, bits, ...rest] = network.trim().split("/");
  if (rest.length > 0 || !isIPAddress(address)) return undefined;
  const version = address.includes(":") ? 6 : 4;
  if (bits === undefined) return version;
  const max = version === 4 ? 32 : 128;
  return /^\d+$/.test(bits) && Number(bits) >= 1 && Number(bits) <= max
    ? version
    : undefined;
};

export const pskError = (form: IPsecForm) => {
  const n = form.psk.length;
  if (n === 0) return form.pskSet ? undefined : "Required";
  return n < PSK_MIN || n > PSK_MAX
    ? `${PSK_MIN} to ${PSK_MAX} characters`
    : undefined;
};

const PSK_ALPHABET =
  "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789";

export const generatePSK = (length = 32) => {
  const out: string[] = [];
  const bytes = new Uint8Array(1);
  while (out.length < length) {
    crypto.getRandomValues(bytes);
    if (bytes[0] < 256 - (256 % PSK_ALPHABET.length))
      out.push(PSK_ALPHABET[bytes[0] % PSK_ALPHABET.length]);
  }
  return out.join("");
};

export const networkErrors = (form: IPsecForm) => {
  const seen = new Set<string>();
  return form.networks.map(({ address }) => {
    const n = address.trim();
    if (n === "") return undefined;
    const version = prefixVersion(n);
    if (version === undefined)
      return "An address or a prefix such as 10.45.0.0/16";
    if (version === 4 && !isIPv4(form.innerIPv4.trim()))
      return "Needs an inner IPv4 address";
    if (version === 6 && !isIPv6(form.innerIPv6.trim()))
      return "Needs an inner IPv6 address";
    const key =
      canonicalAddress(n.split("/")[0]) + "/" + (n.split("/")[1] ?? "");
    if (seen.has(key)) return "Duplicate network";
    seen.add(key);
    return undefined;
  });
};

export const isValidIPsec = (form: IPsecForm) => {
  const inner4 = form.innerIPv4.trim();
  const inner6 = form.innerIPv6.trim();
  return (
    form.segwAddress.trim() !== "" &&
    segwAddressError(form.segwAddress) === undefined &&
    (inner4 !== "" || inner6 !== "") &&
    innerError(inner4, 4) === undefined &&
    innerError(inner6, 6) === undefined &&
    form.networks.length > 0 &&
    form.networks.length <= MAX_OPERATOR_NETWORKS &&
    form.networks.every((n) => n.address.trim() !== "") &&
    networkErrors(form).every((e) => e === undefined) &&
    (form.auth === "psk"
      ? pskError(form) === undefined
      : form.segwID.trim() !== "" &&
        form.operatorCA.includes("BEGIN CERTIFICATE"))
  );
};

const optional = (value: string) => value.trim() || undefined;

export const ipsecParams = (form: IPsecForm): IPsec => ({
  segw: { address: form.segwAddress.trim(), id: optional(form.segwID) },
  local_id: optional(form.localID),
  auth: form.auth,
  ...(form.auth === "certificate"
    ? { operator_ca: form.operatorCA.trim() }
    : { psk: form.psk || undefined }),
  inner_addresses: [form.innerIPv4, form.innerIPv6]
    .map((a) => a.trim())
    .filter((a) => a !== ""),
  operator_networks: form.networks.map((n) => n.address.trim()),
  additional_key_exchange: form.additionalKE || undefined,
});
