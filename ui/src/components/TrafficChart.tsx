import { useMemo } from "react";
import { Box, Typography } from "@mui/material";
import { useTheme } from "@mui/material/styles";
import NorthIcon from "@mui/icons-material/North";
import SouthIcon from "@mui/icons-material/South";
import { BarChart } from "@mui/x-charts/BarChart";
import type { TrafficRow, TrafficStep } from "@/queries/traffic";
import {
  UNIT_FACTORS,
  bucketLabel,
  buckets,
  chooseUnit,
  formatTraffic,
  operatorLabel,
  totalBytes,
} from "@/utils/traffic";

export type TrafficChartMode = "direction" | "operator";

type Point = Record<string, number | string>;

export function TrafficTotals({ rows }: { rows: TrafficRow[] }) {
  const theme = useTheme();
  const downlink = rows.reduce((sum, r) => sum + r.downlink_bytes, 0);
  const uplink = rows.reduce((sum, r) => sum + r.uplink_bytes, 0);

  return (
    <Box sx={{ display: "flex", gap: 3 }}>
      <Box
        sx={{ display: "flex", alignItems: "center", gap: 0.5 }}
        aria-label={`Downlink ${formatTraffic(downlink)}`}
      >
        <SouthIcon
          sx={{ fontSize: 16, color: theme.palette.chart.downlink }}
          aria-hidden
        />
        <Typography variant="body2" color="textSecondary">
          Downlink {formatTraffic(downlink)}
        </Typography>
      </Box>
      <Box
        sx={{ display: "flex", alignItems: "center", gap: 0.5 }}
        aria-label={`Uplink ${formatTraffic(uplink)}`}
      >
        <NorthIcon
          sx={{ fontSize: 16, color: theme.palette.chart.uplink }}
          aria-hidden
        />
        <Typography variant="body2" color="textSecondary">
          Uplink {formatTraffic(uplink)}
        </Typography>
      </Box>
    </Box>
  );
}

export interface OperatorSeries {
  key: string;
  label: string;
  color: string;
  bytes: number;
}

const operatorKey = (row: TrafficRow) =>
  row.operator ? `op${row.operator.id}` : "all";

export function operatorSeries(
  rows: TrafficRow[],
  colors: string[],
): OperatorSeries[] {
  const byKey = new Map<string, OperatorSeries>();
  for (const row of rows) {
    const key = operatorKey(row);
    const entry = byKey.get(key) ?? {
      key,
      label: row.operator ? operatorLabel(row.operator) : "All",
      color: "",
      bytes: 0,
    };
    entry.bytes += totalBytes(row);
    byKey.set(key, entry);
  }
  return [...byKey.values()]
    .sort((a, b) => a.label.localeCompare(b.label))
    .map((entry, i) => ({ ...entry, color: colors[i % colors.length] }));
}

export function AggregationOff({ minHeight }: { minHeight?: number }) {
  return (
    <Box
      sx={{
        flex: 1,
        minHeight,
        display: "flex",
        flexDirection: "column",
        alignItems: "center",
        justifyContent: "center",
        textAlign: "center",
      }}
    >
      <Typography variant="body1">User-plane aggregation is off</Typography>
      <Typography variant="body2" color="textSecondary">
        Turn it on to measure traffic.
      </Typography>
    </Box>
  );
}

export function OperatorLegend({ rows }: { rows: TrafficRow[] }) {
  const theme = useTheme();
  return (
    <Box sx={{ display: "flex", flexWrap: "wrap", columnGap: 2, rowGap: 0.5 }}>
      {operatorSeries(rows, theme.palette.chart.series).map((s) => (
        <Box
          key={s.key}
          sx={{ display: "flex", alignItems: "center", gap: 0.75 }}
        >
          <Box
            aria-hidden
            sx={{ width: 10, height: 10, borderRadius: 0.5, bgcolor: s.color }}
          />
          <Typography variant="body2" color="textSecondary">
            {s.label} {formatTraffic(s.bytes)}
          </Typography>
        </Box>
      ))}
    </Box>
  );
}

export default function TrafficChart({
  rows,
  start,
  end,
  step,
  mode = "direction",
  height,
  compact = false,
}: {
  rows: TrafficRow[];
  start: string;
  end: string;
  step: TrafficStep;
  mode?: TrafficChartMode;
  height?: number;
  compact?: boolean;
}) {
  const theme = useTheme();

  const { dataset, series, unit } = useMemo(() => {
    const times = buckets(start, end, step);
    const byTime = new Map<string, Point>(
      times.map((t) => [t, { time: bucketLabel(t, step) }]),
    );

    for (const row of rows) {
      if (!row.time) continue;
      const point = byTime.get(new Date(row.time).toISOString());
      if (!point) continue;
      if (mode === "direction") {
        point.downlink = Number(point.downlink ?? 0) + row.downlink_bytes;
        point.uplink = Number(point.uplink ?? 0) + row.uplink_bytes;
        continue;
      }
      const key = operatorKey(row);
      point[key] = Number(point[key] ?? 0) + totalBytes(row);
    }

    const seriesKeys =
      mode === "direction"
        ? [
            ["downlink", "Downlink", theme.palette.chart.downlink],
            ["uplink", "Uplink", theme.palette.chart.uplink],
          ]
        : operatorSeries(rows, theme.palette.chart.series).map((o) => [
            o.key,
            o.label,
            o.color,
          ]);

    const points = [...byTime.values()];
    let max = 0;
    for (const p of points) {
      let stacked = 0;
      for (const [key] of seriesKeys) {
        p[key] = Number(p[key] ?? 0);
        stacked += p[key] as number;
      }
      max = Math.max(max, stacked);
    }
    const chosen = chooseUnit(max);
    for (const p of points) {
      for (const [key] of seriesKeys) {
        p[key] = (p[key] as number) / UNIT_FACTORS[chosen];
      }
    }

    return {
      unit: chosen,
      dataset: points,
      series: seriesKeys.map(([key, label, color]) => ({
        dataKey: key,
        label,
        color,
        stack: "total",
        valueFormatter: (v: number | null) =>
          v === null ? "" : formatTraffic(v * UNIT_FACTORS[chosen]),
      })),
    };
  }, [rows, start, end, step, mode, theme]);

  return (
    <BarChart
      dataset={dataset}
      xAxis={[
        {
          scaleType: "band",
          dataKey: "time",
          label: compact
            ? undefined
            : step === "hour"
              ? "Hour (UTC)"
              : "Day (UTC)",
        },
      ]}
      yAxis={[{ label: compact ? unit : `Traffic (${unit})`, width: 64 }]}
      series={series}
      height={height}
      hideLegend={compact}
      slotProps={{
        legend: {
          direction: "horizontal",
          position: { vertical: "bottom", horizontal: "center" },
        },
      }}
    />
  );
}
