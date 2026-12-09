import { apiFetch, type Page, withQuery } from "@/queries/utils";

export type Protocol = "S1AP" | "NGAP";
export type Side = "radio" | "core";
export type Direction = "received" | "sent";

export interface EnumField {
  label: string;
  value: number;
  type: "enum";
}

export interface DecodedMessage {
  summary?: string;
  pdu_type: string;
  procedure_code: EnumField;
  criticality: EnumField;
  value: unknown;
}

export interface SignallingMessageLeg {
  id: number;
  timestamp: string;
  protocol: Protocol;
  message_type: string;
  side: Side;
  direction: Direction;
  local_address: string;
  remote_address: string;
  radio: string | null;
  radio_name: string | null;
  operator: string | null;
  raw?: string;
  decoded?: DecodedMessage;
}

export interface SignallingMessage extends SignallingMessageLeg {
  legs: SignallingMessageLeg[];
}

export interface SignallingMessageFilter {
  protocol?: string;
  side?: Side;
  direction?: Direction;
  flow?: "uplink" | "downlink";
  messageType?: string;
  radio?: string;
  operator?: string;
  start?: string;
  end?: string;
}

export interface SignallingMessageSettings {
  enabled: boolean;
  retention_days: number;
  max_size_gb: number;
  stored_bytes: number;
}

export type SignallingMessageSettingsParams = Omit<
  SignallingMessageSettings,
  "stored_bytes"
>;

export const SIGNALLING_MESSAGES_PATH = "/signalling-messages";

export const listSignallingMessages = ({
  page = 1,
  perPage = 25,
  filter = {},
}: {
  page?: number;
  perPage?: number;
  filter?: SignallingMessageFilter;
}) =>
  apiFetch<Page<SignallingMessage> & { total_count_capped: boolean }>(
    withQuery("/api/v1/signalling-messages", {
      page,
      per_page: perPage,
      protocol: filter.protocol,
      side: filter.side,
      direction: filter.direction,
      flow: filter.flow,
      start: filter.start,
      end: filter.end,
      message_type: filter.messageType,
      radio: filter.radio,
      operator: filter.operator,
    }),
  );

export const getSignallingMessage = (id: number) =>
  apiFetch<SignallingMessage>(`/api/v1/signalling-messages/${id}`);

export const clearSignallingMessages = () =>
  apiFetch<unknown>("/api/v1/signalling-messages", { method: "DELETE" });

export const getSignallingMessageSettings = () =>
  apiFetch<SignallingMessageSettings>("/api/v1/signalling-messages/settings");

export const updateSignallingMessageSettings = (
  params: SignallingMessageSettingsParams,
) =>
  apiFetch<SignallingMessageSettings>("/api/v1/signalling-messages/settings", {
    method: "PUT",
    body: params,
  });
