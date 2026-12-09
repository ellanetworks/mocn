import {
  CUSTOM_RANGE,
  DAILY_RANGES,
  type TimeRangeValue,
} from "@/components/TimeRangePicker";
import type {
  TrafficOperator,
  TrafficRow,
  TrafficStep,
} from "@/queries/traffic";

export type DataUnit = "B" | "kB" | "MB" | "GB" | "TB";

export const UNIT_FACTORS: Record<DataUnit, number> = {
  B: 1,
  kB: 1000,
  MB: 1000 ** 2,
  GB: 1000 ** 3,
  TB: 1000 ** 4,
};

export const chooseUnit = (maxBytes: number): DataUnit => {
  if (maxBytes >= UNIT_FACTORS.TB) return "TB";
  if (maxBytes >= UNIT_FACTORS.GB) return "GB";
  if (maxBytes >= UNIT_FACTORS.MB) return "MB";
  if (maxBytes >= UNIT_FACTORS.kB) return "kB";
  return "B";
};

export const formatTraffic = (bytes: number): string => {
  if (!Number.isFinite(bytes)) return "";
  const unit = chooseUnit(Math.abs(bytes));
  const value = bytes / UNIT_FACTORS[unit];
  const decimals = unit === "B" || value >= 100 ? 0 : value >= 10 ? 1 : 2;
  return `${value.toFixed(decimals)} ${unit}`;
};

const HOUR_MS = 60 * 60_000;
const DAY_MS = 24 * HOUR_MS;

export const DEFAULT_TRAFFIC_RANGE = "7d";

const startOfUTCDay = (at: number) => at - (at % DAY_MS);

export const trafficRange = (
  value: TimeRangeValue,
  now: number = Date.now(),
): { start: string; end: string } => {
  const today = startOfUTCDay(now);
  if (value.preset === CUSTOM_RANGE && value.from && value.to) {
    return {
      start: new Date(value.from).toISOString(),
      end: new Date(value.to).toISOString(),
    };
  }
  const range =
    DAILY_RANGES.find((r) => r.value === value.preset) ??
    DAILY_RANGES.find((r) => r.value === DEFAULT_TRAFFIC_RANGE)!;
  return {
    start: new Date(today - range.ms).toISOString(),
    end: new Date(today - (range.endMs ?? 0) + DAY_MS).toISOString(),
  };
};

export const lastSevenDays = (now: number = Date.now()) =>
  trafficRange({ preset: "7d", from: "", to: "" }, now);

export const stepFor = (start: string, end: string): TrafficStep =>
  Date.parse(end) - Date.parse(start) <= 2 * DAY_MS ? "hour" : "day";

export const buckets = (
  start: string,
  end: string,
  step: TrafficStep,
  now: number = Date.now(),
): string[] => {
  const size = step === "hour" ? HOUR_MS : DAY_MS;
  const last = Math.min(Date.parse(end), now);
  const out: string[] = [];
  for (let at = Date.parse(start); at < last; at += size) {
    out.push(new Date(at).toISOString());
  }
  return out;
};

const MONTHS = [
  "Jan",
  "Feb",
  "Mar",
  "Apr",
  "May",
  "Jun",
  "Jul",
  "Aug",
  "Sep",
  "Oct",
  "Nov",
  "Dec",
];

export const bucketLabel = (iso: string, step: TrafficStep): string => {
  const d = new Date(iso);
  const day = `${MONTHS[d.getUTCMonth()]} ${d.getUTCDate()}`;
  if (step === "day") return day;
  return `${day} ${String(d.getUTCHours()).padStart(2, "0")}:00`;
};

export const plmnLabel = (plmn: { mcc: string; mnc: string }) =>
  `${plmn.mcc}-${plmn.mnc}`;

export const operatorLabel = (o: TrafficOperator) =>
  o.deleted ? `${o.name || `Operator ${o.id}`} (deleted)` : o.name;

export const totalBytes = (row: TrafficRow) =>
  row.uplink_bytes + row.downlink_bytes;
