import { apiFetch } from "@/queries/utils";

export type ENBIDType = "macro" | "home" | "short_macro" | "long_macro";

export type MMEState = "disconnected" | "connected" | "up" | "setup_failed";

export type AMFState = "disconnected" | "connected" | "up" | "setup_failed";

export type RANNodeType = "eNB" | "gNB";

export interface PLMN {
  mcc: string;
  mnc: string;
}

export interface GlobalENBID {
  plmn: PLMN;
  enb_id_type: ENBIDType;
  enb_id: number;
}

export interface GlobalGNBID {
  plmn: PLMN;
  gnb_id: number;
  bit_length: number;
}

export const CORE_NODE_KINDS = ["MME", "AMF"] as const;

export type CoreNodeKind = (typeof CORE_NODE_KINDS)[number];

export interface CoreNode {
  tnl_addresses: string[];
}

export interface ServedGUMMEIsItem {
  served_plmns: PLMN[];
  served_group_ids: number[];
  served_mmecs: number[];
}

export type MMEOverloadAction =
  | "reject_non_emergency_mo_dt"
  | "reject_rrc_cr_signalling"
  | "permit_emergency_sessions_and_mobile_terminated_services_only"
  | "permit_high_priority_sessions_and_mobile_terminated_services_only"
  | "reject_delay_tolerant_access"
  | "permit_high_priority_sessions_and_exception_reporting_and_mobile_terminated_services_only"
  | "not_accept_mo_data_or_delay_tolerant_access_from_cp_ciot";

export interface GUMMEI {
  plmn: PLMN;
  mme_group_id: number;
  mme_code: number;
}

export interface MMEOverload {
  gummei: GUMMEI;
  overload_action: MMEOverloadAction;
  traffic_load_reduction_indication?: number;
}

export interface MMEStatus {
  state: MMEState;
  since: string;
  primary_tnl_address?: string;
  mme_name?: string;
  served_gummeis?: ServedGUMMEIsItem[];
  relative_mme_capacity?: number;
  overload?: MMEOverload[];
  ue_connections: number;
}

export interface MME extends CoreNode {
  status?: MMEStatus;
}

export type AMFOverloadAction = Extract<
  MMEOverloadAction,
  | "reject_non_emergency_mo_dt"
  | "reject_rrc_cr_signalling"
  | "permit_emergency_sessions_and_mobile_terminated_services_only"
  | "permit_high_priority_sessions_and_mobile_terminated_services_only"
>;

export interface GUAMI {
  plmn: PLMN;
  amf_region_id: number;
  amf_set_id: number;
  amf_pointer: number;
}

export interface SNSSAI {
  sst: number;
  sd?: string;
}

export interface PLMNSupport {
  plmn: PLMN;
  snssais: SNSSAI[];
}

export interface SliceOverload {
  snssais: SNSSAI[];
  overload_action?: AMFOverloadAction;
  traffic_load_reduction_indication?: number;
}

export interface AMFOverload {
  guamis: GUAMI[];
  overload_action?: AMFOverloadAction;
  traffic_load_reduction_indication?: number;
  slices?: SliceOverload[];
}

export interface AMFStatus {
  state: AMFState;
  since: string;
  primary_tnl_address?: string;
  amf_name?: string;
  served_guamis?: GUAMI[];
  plmn_support?: PLMNSupport[];
  relative_amf_capacity?: number;
  unavailable_guamis?: GUAMI[];
  overload?: AMFOverload[];
  ue_connections: number;
}

export interface AMF extends CoreNode {
  status?: AMFStatus;
}

export type UserPlaneState = "ready" | "unavailable" | "off";

export type UserPlaneReason =
  | "not_connected"
  | "no_route"
  | "route_mismatch"
  | "no_address"
  | "interface_error"
  | "too_many_operators";

export interface UserPlaneStatus {
  state: UserPlaneState;
  reason?: UserPlaneReason;
  interface?: string;
  addresses: string[];
  since: string;
}

export interface UserPlane {
  aggregation?: boolean;
  status?: UserPlaneStatus;
}

export interface Operator {
  name: string;
  pws_operator: boolean;
  plmns: PLMN[];
  global_enb_id?: GlobalENBID;
  global_gnb_id?: GlobalGNBID;
  mmes: MME[];
  amfs: AMF[];
  user_plane?: UserPlane;
  ipsec?: IPsec;
  ue_connections?: number;
  ue_connections_by_radio?: RadioUEConnections[];
}

export type IPsecAuth = "certificate" | "psk";

export type KeyExchange = "ml-kem-768" | "ml-kem-1024";

export interface IPsecCertificate {
  origin: "imported" | "generated";
  subject: string;
  sans: string[];
  not_after: string;
  warnings: string[];
  chain?: string;
}

export interface IPsecCSR {
  subject: string;
  sans: string[];
  csr?: string;
}

export interface IPsec {
  segw: { address: string; id?: string };
  local_id?: string;
  auth: IPsecAuth;
  operator_ca?: string;
  psk?: string;
  psk_set?: boolean;
  inner_addresses: string[];
  operator_networks: string[];
  additional_key_exchange?: KeyExchange;
  status?: IPsecStatus;
  certificate?: IPsecCertificate;
  csr?: IPsecCSR;
}

export type IPsecState = "up" | "connecting" | "down" | "unavailable";

export type IPsecReason = NonNullable<IPsecStatus["reason"]>;

export interface IPsecStatus {
  state: IPsecState;
  segw_address?: string;
  since: string;
  reason?:
    | "no_answer"
    | "resolve_failed"
    | "auth_failed"
    | "certificate_invalid"
    | "certificate_missing"
    | "proposal_rejected"
    | "config_invalid"
    | "other";
  error?: string;
  peer_certificate?: { subject: string; not_after: string };
}

export interface RadioUEConnections {
  ref: string;
  type: RANNodeType;
  global_enb_id?: GlobalENBID;
  global_gnb_id?: GlobalGNBID;
  name?: string;
  ue_connections: number;
}

const operatorUrl = (name: string) =>
  `/api/v1/operators/${encodeURIComponent(name)}`;

export const listOperators = async (): Promise<Operator[]> => {
  const { items } = await apiFetch<{ items: Operator[] }>("/api/v1/operators");
  return items;
};

export const getOperator = (name: string): Promise<Operator> =>
  apiFetch<Operator>(operatorUrl(name));

export const createOperator = (operator: Operator): Promise<Operator> =>
  apiFetch<Operator>("/api/v1/operators", { method: "POST", body: operator });

export const updateOperator = (
  name: string,
  operator: Operator,
): Promise<Operator> =>
  apiFetch<Operator>(operatorUrl(name), { method: "PUT", body: operator });

export const deleteOperator = async (name: string): Promise<void> => {
  await apiFetch(operatorUrl(name), { method: "DELETE" });
};

export const resetIPsec = async (name: string): Promise<void> => {
  await apiFetch(`${operatorUrl(name)}/ipsec/reset`, { method: "POST" });
};

const ipsecUrl = (name: string, path: string) =>
  `${operatorUrl(name)}/ipsec/${path}`;

export const getIPsecCertificate = (name: string) =>
  apiFetch<IPsecCertificate>(ipsecUrl(name, "certificate"));

export const installIPsecCertificate = (
  name: string,
  body: { certificate_chain: string; private_key?: string },
) =>
  apiFetch<IPsecCertificate>(ipsecUrl(name, "certificate"), {
    method: "PUT",
    body,
  });

export const createIPsecCSR = (
  name: string,
  body: { subject: string; sans: string[] },
) => apiFetch<IPsecCSR>(ipsecUrl(name, "csr"), { method: "POST", body });

export const getIPsecCSR = (name: string) =>
  apiFetch<IPsecCSR>(ipsecUrl(name, "csr"));

export const deleteIPsecCSR = async (name: string): Promise<void> => {
  await apiFetch(ipsecUrl(name, "csr"), { method: "DELETE" });
};
