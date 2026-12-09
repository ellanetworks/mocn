import { apiFetch, withQuery } from "@/queries/utils";

export type TrafficStep = "hour" | "day";
export type TrafficGroup = "operator" | "plmn" | "radio" | "none";

export interface TrafficOperator {
  id: number;
  name: string;
  deleted: boolean;
}

export interface TrafficRow {
  time?: string;
  operator?: TrafficOperator;
  plmn?: { mcc: string; mnc: string };
  radio?: { ref: string; name: string | null };
  uplink_bytes: number;
  downlink_bytes: number;
  uplink_packets: number;
  downlink_packets: number;
  forwarded_uplink_bytes: number;
  forwarded_downlink_bytes: number;
  forwarded_uplink_packets: number;
  forwarded_downlink_packets: number;
}

export interface Traffic {
  start: string;
  end: string;
  step?: TrafficStep;
  rows: TrafficRow[];
}

export interface TrafficQuery {
  start: string;
  end: string;
  step?: TrafficStep;
  groupBy: TrafficGroup;
  operator?: string;
  plmn?: string;
  radio?: string;
}

export interface TrafficSettings {
  retention_days: number;
}

export const TRAFFIC_QUERY_KEY = ["traffic"];
export const TRAFFIC_SETTINGS_QUERY_KEY = ["traffic", "settings"];
export const TRAFFIC_REFRESH_MS = 60_000;

export const getTraffic = (q: TrafficQuery) =>
  apiFetch<Traffic>(
    withQuery("/api/v1/traffic", {
      start: q.start,
      end: q.end,
      step: q.step,
      group_by: q.groupBy,
      operator: q.operator,
      plmn: q.plmn,
      radio: q.radio,
    }),
  );

export const clearTraffic = () =>
  apiFetch<unknown>("/api/v1/traffic", { method: "DELETE" });

export const getTrafficSettings = () =>
  apiFetch<TrafficSettings>("/api/v1/traffic/settings");

export const updateTrafficSettings = (settings: TrafficSettings) =>
  apiFetch<TrafficSettings>("/api/v1/traffic/settings", {
    method: "PUT",
    body: settings,
  });
