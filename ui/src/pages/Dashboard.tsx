import { useEffect, useState, type ReactNode } from "react";
import {
  Box,
  Card,
  CardActionArea,
  Chip,
  Skeleton,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
} from "@mui/material";
import Grid from "@mui/material/Grid";
import { useQuery } from "@tanstack/react-query";
import { Link as RouterLink, useNavigate } from "react-router-dom";
import PageHeader from "@/components/PageHeader";
import StateChip from "@/components/StateChip";
import { getMetrics, type Sample, sumOf } from "@/queries/metrics";
import {
  type CoreNode,
  listOperators,
  type Operator,
  type UserPlaneStatus,
} from "@/queries/operators";
import { getStatus } from "@/queries/status";
import { formatDateTime } from "@/utils/dates";
import { operatorPath, USER_PLANE_REASONS } from "@/utils/operators";

export const DASHBOARD_REFRESH_MS = 5000;

const nf = new Intl.NumberFormat();

const BYTE_UNITS = ["B", "KiB", "MiB", "GiB", "TiB"];

const sizeFormat = new Intl.NumberFormat(undefined, {
  maximumFractionDigits: 2,
});

export const formatBytes = (bytes: number): string => {
  let n = bytes;
  let i = 0;
  while (n >= 1024 && i < BYTE_UNITS.length - 1) {
    n /= 1024;
    i++;
  }
  return `${sizeFormat.format(n)} ${BYTE_UNITS[i]}`;
};

export const formatUptime = (seconds: number): string => {
  const s = Math.max(0, Math.floor(seconds));
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d} d ${h} h`;
  if (h > 0) return `${h} h ${m} min`;
  if (m > 0) return `${m} min`;
  return `${s} s`;
};

const tabular = { fontVariantNumeric: "tabular-nums" };

const useNow = (ms: number) => {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), ms);
    return () => clearInterval(id);
  }, [ms]);
  return now;
};

const failedToLoad = (q: { error: Error | null; data: unknown }) =>
  !!q.error && q.data === undefined;

const count = (n: number | undefined) =>
  n === undefined ? "N/A" : nf.format(n);

interface TileProps {
  title: string;
  hint: string;
  value?: ReactNode;
  detail?: ReactNode;
  to?: string;
  loading?: boolean;
  error?: boolean;
}

function Tile({ title, hint, value, detail, to, loading, error }: TileProps) {
  const body = (
    <Box sx={{ p: 2, height: "100%" }}>
      <Typography
        variant="subtitle2"
        component="h3"
        color="textSecondary"
        sx={{ fontWeight: 600 }}
      >
        {title}
      </Typography>
      {loading ? (
        <Skeleton variant="rounded" width={96} height={40} />
      ) : error ? (
        <Typography variant="body2" color="error">
          Failed to load data.
        </Typography>
      ) : (
        <>
          <Typography variant="h4" sx={{ ...tabular, lineHeight: 1.2 }}>
            {value}
          </Typography>
          {detail && (
            <Typography variant="body2" color="textSecondary">
              {detail}
            </Typography>
          )}
        </>
      )}
    </Box>
  );

  return (
    <Tooltip title={hint} arrow describeChild>
      <Card
        variant="outlined"
        sx={{ height: "100%", borderRadius: 2 }}
        tabIndex={to ? -1 : 0}
      >
        {to ? (
          <CardActionArea
            component={RouterLink}
            to={to}
            sx={{ height: "100%" }}
          >
            {body}
          </CardActionArea>
        ) : (
          body
        )}
      </Card>
    </Tooltip>
  );
}

function Section({
  title,
  first,
  children,
}: {
  title: string;
  first?: boolean;
  children: ReactNode;
}) {
  return (
    <Box component="section" aria-label={title} sx={{ mt: first ? 0 : 4 }}>
      <Typography variant="h6" component="h2" sx={{ mb: 1.5 }}>
        {title}
      </Typography>
      {children}
    </Box>
  );
}

interface UpCount {
  up: number;
  total: number;
}

interface OperatorFigures {
  name: string;
  userPlane?: UserPlaneStatus;
  mme: UpCount;
  amf: UpCount;
  ueConnections: number;
}

const upCount = (nodes: (CoreNode & { status?: { state: string } })[]) => ({
  up: nodes.filter((n) => n.status?.state === "up").length,
  total: nodes.length,
});

const operatorFigures = (
  operators: Operator[],
  samples: Sample[],
): OperatorFigures[] =>
  [...operators]
    .sort((a, b) => a.name.localeCompare(b.name))
    .map((o) => ({
      name: o.name,
      userPlane: o.user_plane?.status,
      mme: upCount(o.mmes),
      amf: upCount(o.amfs),
      ueConnections:
        sumOf(samples, "ellamocn_ue_connections", { operator: o.name }) ?? 0,
    }));

function UpChip({ figures }: { figures: UpCount }) {
  if (figures.total === 0) {
    return (
      <Typography variant="body2" color="textSecondary">
        None
      </Typography>
    );
  }
  const color =
    figures.up === figures.total
      ? "success"
      : figures.up === 0
        ? "error"
        : "warning";
  return (
    <Chip
      size="small"
      variant="outlined"
      color={color}
      label={`${figures.up} / ${figures.total} up`}
      sx={tabular}
    />
  );
}

const userPlaneHint = (status: UserPlaneStatus) => {
  const since = `Since ${formatDateTime(status.since, { seconds: true })}`;
  if (!status.reason) return since;
  return `${USER_PLANE_REASONS[status.reason] ?? status.reason}. ${since}`;
};

const headSx = {
  fontWeight: 600,
  whiteSpace: "nowrap",
  color: "text.secondary",
};

const upTotal = ({ up, total }: UpCount) =>
  `${nf.format(up)} / ${nf.format(total)} up`;

function OperatorsTable({ operators }: { operators: OperatorFigures[] }) {
  const navigate = useNavigate();

  if (operators.length === 0) {
    return (
      <Typography variant="body2" color="textSecondary" sx={{ p: 2 }}>
        No operators.
      </Typography>
    );
  }

  const add = (a: UpCount, b: UpCount) => ({
    up: a.up + b.up,
    total: a.total + b.total,
  });
  const total = operators.reduce(
    (sum, o) => ({
      mme: add(sum.mme, o.mme),
      amf: add(sum.amf, o.amf),
      ueConnections: sum.ueConnections + o.ueConnections,
    }),
    {
      mme: { up: 0, total: 0 },
      amf: { up: 0, total: 0 },
      ueConnections: 0,
    },
  );

  return (
    <TableContainer>
      <Table size="small" aria-label="Operators">
        <TableHead>
          <TableRow>
            <TableCell sx={headSx}>Operator</TableCell>
            <TableCell sx={headSx}>4G Core (MMEs)</TableCell>
            <TableCell sx={headSx}>5G Core (AMFs)</TableCell>
            <TableCell sx={headSx}>User Plane</TableCell>
            <TableCell sx={headSx} align="right">
              UE Connections
            </TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {operators.map((o) => (
            <TableRow
              key={o.name}
              hover
              onClick={() => navigate(operatorPath(o.name))}
              sx={{ cursor: "pointer" }}
            >
              <TableCell>
                <Box
                  component={RouterLink}
                  to={operatorPath(o.name)}
                  onClick={(e) => e.stopPropagation()}
                  sx={{
                    color: "text.primary",
                    fontWeight: 600,
                    textDecoration: "none",
                    "&:hover, &:focus-visible": { textDecoration: "underline" },
                  }}
                >
                  {o.name}
                </Box>
              </TableCell>
              <TableCell>
                <UpChip figures={o.mme} />
              </TableCell>
              <TableCell>
                <UpChip figures={o.amf} />
              </TableCell>
              <TableCell>
                {o.userPlane ? (
                  <StateChip
                    state={o.userPlane.state}
                    hint={userPlaneHint(o.userPlane)}
                  />
                ) : (
                  "N/A"
                )}
              </TableCell>
              <TableCell align="right" sx={tabular}>
                {nf.format(o.ueConnections)}
              </TableCell>
            </TableRow>
          ))}
          <TableRow sx={{ "& td": { borderBottom: 0, fontWeight: 600 } }}>
            <TableCell>Total</TableCell>
            <TableCell sx={tabular}>{upTotal(total.mme)}</TableCell>
            <TableCell sx={tabular}>{upTotal(total.amf)}</TableCell>
            <TableCell />
            <TableCell align="right" sx={tabular}>
              {nf.format(total.ueConnections)}
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </TableContainer>
  );
}

function SystemItem({
  label,
  hint,
  children,
}: {
  label: string;
  hint: string;
  children: ReactNode;
}) {
  return (
    <Tooltip title={hint} arrow describeChild>
      <Grid size={{ xs: 6, sm: 4, md: 2 }} tabIndex={0}>
        <Typography
          component="dt"
          variant="caption"
          color="textSecondary"
          sx={{ fontWeight: 600 }}
        >
          {label}
        </Typography>
        <Typography component="dd" sx={{ m: 0, ...tabular }}>
          {children}
        </Typography>
      </Grid>
    </Tooltip>
  );
}

const TILE = { xs: 12, sm: 4 };

export default function Dashboard() {
  const now = useNow(1000);

  const metrics = useQuery({
    queryKey: ["metrics"],
    queryFn: getMetrics,
    refetchInterval: DASHBOARD_REFRESH_MS,
  });

  const operatorList = useQuery({
    queryKey: ["operators"],
    queryFn: listOperators,
    refetchInterval: DASHBOARD_REFRESH_MS,
  });

  const status = useQuery({
    queryKey: ["status"],
    queryFn: getStatus,
    staleTime: Infinity,
  });

  const samples = metrics.data ?? [];
  const metricsLoading = metrics.isPending;
  const metricsFailed = failedToLoad(metrics);
  const aggregation = status.data?.user_plane_aggregation;

  const radios = sumOf(samples, "ellamocn_radio_associations", {
    state: "up",
  });
  const refusedRadios = sumOf(samples, "ellamocn_radio_associations", {
    state: "setup_failed",
  });
  const ueConnections =
    sumOf(samples, "ellamocn_ue_connections") ??
    (radios === undefined ? undefined : 0);
  const operators = operatorFigures(operatorList.data ?? [], samples);

  const memory = sumOf(samples, "process_resident_memory_bytes");
  const database = sumOf(samples, "ellamocn_database_storage_bytes");
  const startedAt = sumOf(samples, "process_start_time_seconds");
  const datapathMemory = sumOf(
    samples,
    "ellamocn_user_plane_bpf_map_memory_bytes",
  );
  const mapFill = samples
    .filter((s) => s.name === "ellamocn_user_plane_bpf_map_entries")
    .map((s) => {
      const max = sumOf(samples, "ellamocn_user_plane_bpf_map_max_entries", {
        map: s.labels.map,
      });
      return max ? s.value / max : 0;
    });
  const fullest = mapFill.length ? Math.max(...mapFill) : undefined;

  return (
    <Box component="section" aria-labelledby="dashboard-title">
      <PageHeader id="dashboard-title" title="Dashboard" />

      <Section title="Overview" first>
        <Grid container spacing={2}>
          <Grid size={TILE}>
            <Tile
              title="Radios"
              hint="4G and 5G radios connected to Ella MOCN and ready (S1 Setup or NG Setup done). Radios whose setup Ella MOCN refused are counted apart."
              to="/radios"
              loading={metricsLoading}
              error={metricsFailed}
              value={count(radios)}
              detail={
                refusedRadios
                  ? `${nf.format(refusedRadios)} setup failed`
                  : undefined
              }
            />
          </Grid>
          <Grid size={TILE}>
            <Tile
              title="Operators"
              hint="Operators configured in Ella MOCN."
              to="/operators"
              loading={operatorList.isPending}
              error={failedToLoad(operatorList)}
              value={count(operatorList.data?.length)}
            />
          </Grid>
          <Grid size={TILE}>
            <Tile
              title="UE Connections"
              hint="Devices connected through Ella MOCN, across every operator: one per active phone, over 4G (S1) or 5G (NG)."
              loading={metricsLoading}
              error={metricsFailed}
              value={count(ueConnections)}
            />
          </Grid>
        </Grid>
      </Section>

      <Section title="Operators">
        <Card variant="outlined" sx={{ borderRadius: 2 }}>
          {operatorList.isPending ? (
            <Skeleton variant="rounded" height={120} sx={{ m: 2 }} />
          ) : failedToLoad(operatorList) ? (
            <Typography variant="body2" color="error" sx={{ p: 2 }}>
              Failed to load data.
            </Typography>
          ) : (
            <OperatorsTable operators={operators} />
          )}
        </Card>
      </Section>

      <Section title="System">
        <Card variant="outlined" sx={{ borderRadius: 2, p: 2 }}>
          {metricsLoading ? (
            <Skeleton variant="rounded" height={40} />
          ) : metricsFailed ? (
            <Typography variant="body2" color="error">
              Failed to load data.
            </Typography>
          ) : (
            <Grid container spacing={2} component="dl" sx={{ m: 0 }}>
              <SystemItem label="Version" hint="Version of Ella MOCN.">
                {status.data?.version ?? "N/A"}
              </SystemItem>
              <SystemItem
                label="Uptime"
                hint={
                  startedAt === undefined
                    ? "Time since the MOCN process was started."
                    : `Started ${formatDateTime(new Date(startedAt * 1000).toISOString())}.`
                }
              >
                {startedAt === undefined
                  ? "N/A"
                  : formatUptime(now / 1000 - startedAt)}
              </SystemItem>
              <SystemItem
                label="Process Memory"
                hint="RAM used by the MOCN process (resident set size): what the operating system and a container memory limit count."
              >
                {memory === undefined ? "N/A" : formatBytes(memory)}
              </SystemItem>
              <SystemItem
                label="Database Size"
                hint="Size of the database on disk, its write-ahead log included."
              >
                {database === undefined ? "N/A" : formatBytes(database)}
              </SystemItem>
              <SystemItem
                label="User-Plane Aggregation"
                hint="Whether Ella MOCN can relay operators' user traffic (ran.user_plane.enabled in the configuration file). Each operator then turns it on or off."
              >
                {aggregation === undefined ? "N/A" : aggregation ? "On" : "Off"}
              </SystemItem>
              <SystemItem
                label="Datapath Memory"
                hint="Kernel memory held by the eBPF tables of the user-plane datapath, and how full the fullest table is. Off: user-plane aggregation is off, so the datapath is not loaded."
              >
                {aggregation === false
                  ? "Off"
                  : datapathMemory === undefined
                    ? "N/A"
                    : `${formatBytes(datapathMemory)}${
                        fullest === undefined
                          ? ""
                          : ` · ${Math.round(fullest * 100)}% full`
                      }`}
              </SystemItem>
            </Grid>
          )}
        </Card>
      </Section>
    </Box>
  );
}
