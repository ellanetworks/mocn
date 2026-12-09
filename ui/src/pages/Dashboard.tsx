import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  Box,
  Card,
  type CardProps,
  CardActionArea,
  CardContent,
  CardHeader,
  Skeleton,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
  useMediaQuery,
} from "@mui/material";
import Grid from "@mui/material/Grid";
import { useTheme } from "@mui/material/styles";
import { useQuery } from "@tanstack/react-query";
import { Link as RouterLink, useNavigate } from "react-router-dom";
import PageHeader from "@/components/PageHeader";
import TrafficChart, { AggregationOff } from "@/components/TrafficChart";
import { useAuth } from "@/contexts/AuthContext";
import { getMetrics, type Sample, sumOf } from "@/queries/metrics";
import {
  type CoreNode,
  listOperators,
  type Operator,
  type UserPlaneState,
  type UserPlaneStatus,
} from "@/queries/operators";
import { getStatus } from "@/queries/status";
import {
  getTraffic,
  TRAFFIC_QUERY_KEY,
  TRAFFIC_REFRESH_MS,
} from "@/queries/traffic";
import { formatDateTime } from "@/utils/dates";
import { operatorPath, USER_PLANE_REASONS } from "@/utils/operators";
import { lastSevenDays } from "@/utils/traffic";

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

const failedToLoad = (q: { error: Error | null; data: unknown }) =>
  !!q.error && q.data === undefined;

const count = (n: number | undefined) =>
  n === undefined ? "N/A" : nf.format(n);

const headerSx = {
  backgroundColor: "backgroundSubtle",
  borderTopLeftRadius: 8,
  borderTopRightRadius: 8,
  "& .MuiCardHeader-title": { fontWeight: 600, fontSize: "1rem" },
  "& .MuiCardHeader-action": { alignSelf: "center", m: 0 },
};

const titleLinkSx = {
  textDecoration: "none",
  color: "inherit",
  "&:hover": { textDecoration: "underline" },
};

interface PanelProps extends Omit<CardProps, "title"> {
  title: string;
  to?: string;
  loading?: boolean;
  error?: boolean;
  minHeight?: number;
  alignTop?: boolean;
  children?: ReactNode;
}

function Panel({
  title,
  to,
  loading,
  error,
  minHeight = 104,
  alignTop,
  children,
  ...cardProps
}: PanelProps) {
  return (
    <Card
      {...cardProps}
      sx={{
        height: "100%",
        display: "flex",
        flexDirection: "column",
        borderRadius: 3,
        boxShadow: 2,
      }}
    >
      <CardHeader
        title={
          to ? (
            <Box component={RouterLink} to={to} sx={titleLinkSx}>
              {title}
            </Box>
          ) : (
            title
          )
        }
        slotProps={{ title: { component: "h3" } }}
        sx={headerSx}
      />
      <CardContent
        sx={{
          flexGrow: 1,
          display: "flex",
          alignItems: alignTop ? "flex-start" : "center",
          justifyContent: alignTop ? "flex-start" : "center",
          minHeight,
        }}
      >
        {loading ? (
          <Skeleton
            variant="rounded"
            width={alignTop ? "100%" : 120}
            height={alignTop ? minHeight - 32 : 40}
          />
        ) : error ? (
          <Typography variant="body2" color="error">
            Failed to load data.
          </Typography>
        ) : (
          children
        )}
      </CardContent>
    </Card>
  );
}

interface KpiCardProps {
  title: string;
  hint: string;
  value?: string;
  detail?: string;
  loading?: boolean;
  error?: boolean;
  to?: string;
}

function KpiCard({ title, hint, value, detail, to, ...state }: KpiCardProps) {
  const content = (
    <Box sx={{ textAlign: "center" }}>
      <Typography variant="h4">{value}</Typography>
      {detail && (
        <Typography variant="body2" color="textSecondary">
          {detail}
        </Typography>
      )}
    </Box>
  );

  if (to) {
    return (
      <Tooltip title={hint} arrow describeChild>
        <CardActionArea
          component={RouterLink}
          to={to}
          sx={{ height: "100%", borderRadius: 3 }}
        >
          <Panel title={title} {...state}>
            {content}
          </Panel>
        </CardActionArea>
      </Tooltip>
    );
  }

  return (
    <Tooltip title={hint} arrow describeChild>
      <Panel title={title} tabIndex={0} {...state}>
        {content}
      </Panel>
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
    <Box component="section" aria-label={title}>
      <Typography variant="h5" component="h2" sx={{ mt: first ? 0 : 3, mb: 2 }}>
        {title}
      </Typography>
      <Grid container spacing={4} sx={{ alignItems: "stretch" }}>
        {children}
      </Grid>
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

function UpText({ figures }: { figures: UpCount }) {
  if (figures.total === 0) {
    return (
      <Box component="span" sx={{ color: "text.secondary" }}>
        None
      </Box>
    );
  }
  const color =
    figures.up === figures.total
      ? undefined
      : figures.up === 0
        ? "error.main"
        : "warning.main";
  return (
    <Box component="span" sx={{ ...tabular, color }}>
      {`${figures.up} / ${figures.total} up`}
    </Box>
  );
}

const USER_PLANE_TEXT: Record<
  UserPlaneState,
  { label: string; color?: string }
> = {
  ready: { label: "Ready" },
  unavailable: { label: "Unavailable", color: "error.main" },
  off: { label: "Off", color: "text.secondary" },
};

function UserPlaneText({ status }: { status: UserPlaneStatus }) {
  const { label, color } = USER_PLANE_TEXT[status.state] ?? {
    label: status.state,
  };
  return (
    <Tooltip title={userPlaneHint(status)} arrow describeChild>
      <Box component="span" tabIndex={0} sx={{ color }}>
        {label}
      </Box>
    </Tooltip>
  );
}

const userPlaneHint = (status: UserPlaneStatus) => {
  const since = `Since ${formatDateTime(status.since, { seconds: true })}`;
  if (!status.reason) return since;
  return `${USER_PLANE_REASONS[status.reason] ?? status.reason}. ${since}`;
};

const headSx = { fontWeight: 600, whiteSpace: "nowrap" };

const upTotal = ({ up, total }: UpCount) =>
  `${nf.format(up)} / ${nf.format(total)} up`;

const MIN_TABLE_HEIGHT = 160;

function useFitToWindow(enabled: boolean) {
  const ref = useRef<HTMLDivElement>(null);
  const [maxHeight, setMaxHeight] = useState<number>();

  useEffect(() => {
    if (!enabled) return;
    const measure = () => {
      const el = ref.current;
      if (!el) return;
      const overflow =
        document.documentElement.scrollHeight - window.innerHeight;
      const height = el.getBoundingClientRect().height;
      setMaxHeight(Math.max(MIN_TABLE_HEIGHT, Math.floor(height - overflow)));
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(document.body);
    window.addEventListener("resize", measure);
    return () => {
      observer.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [enabled]);

  return { ref, maxHeight: enabled ? maxHeight : undefined };
}

function OperatorsTable({
  operators,
  fit,
}: {
  operators: OperatorFigures[];
  fit: boolean;
}) {
  const { ref, maxHeight } = useFitToWindow(fit);
  const navigate = useNavigate();

  if (operators.length === 0) {
    return (
      <Typography variant="body2" color="textSecondary">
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
    <TableContainer ref={ref} sx={{ maxHeight }}>
      <Table size="small" aria-label="Operators" stickyHeader>
        <TableHead>
          <TableRow>
            <TableCell sx={headSx}>Operator</TableCell>
            <TableCell sx={headSx}>MMEs (4G)</TableCell>
            <TableCell sx={headSx}>AMFs (5G)</TableCell>
            <TableCell sx={headSx}>User Plane</TableCell>
            <TableCell sx={headSx} align="right">
              UEs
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
              <TableCell sx={{ whiteSpace: "nowrap" }}>
                <Box
                  component={RouterLink}
                  to={operatorPath(o.name)}
                  onClick={(e) => e.stopPropagation()}
                >
                  {o.name}
                </Box>
              </TableCell>
              <TableCell>
                <UpText figures={o.mme} />
              </TableCell>
              <TableCell>
                <UpText figures={o.amf} />
              </TableCell>
              <TableCell>
                {o.userPlane ? <UserPlaneText status={o.userPlane} /> : "N/A"}
              </TableCell>
              <TableCell align="right" sx={tabular}>
                {nf.format(o.ueConnections)}
              </TableCell>
            </TableRow>
          ))}
          <TableRow sx={{ "& td": { fontWeight: 600 } }}>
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
      <Grid size={{ xs: 6, sm: 4, md: "grow" }} tabIndex={0}>
        <Typography component="dt" variant="body2" color="textSecondary">
          {label}
        </Typography>
        <Typography
          component="dd"
          variant="body1"
          sx={{ m: 0, overflowWrap: "anywhere" }}
        >
          {children}
        </Typography>
      </Grid>
    </Tooltip>
  );
}

const ENCRYPTION_KEYS: Record<string, { label: string; hint: string }> = {
  file: {
    label: "File",
    hint: "A key file protects the stored IPsec keys and login secrets.",
  },
  pkcs11: {
    label: "HSM",
    hint: "A key on an HSM protects the stored IPsec keys and login secrets. The key never leaves the HSM.",
  },
};

const LOCKED_HINT =
  "The MOCN cannot use its encryption key: logins fail and IPsec tunnels cannot come up, but radios stay connected. It unlocks once the key is back.";

const TILE = { xs: 12, sm: "grow" } as const;

function TrafficPanel({ aggregation }: { aggregation?: boolean }) {
  const { start, end } = lastSevenDays();
  const traffic = useQuery({
    queryKey: [...TRAFFIC_QUERY_KEY, "dashboard", start, end],
    queryFn: () => getTraffic({ start, end, step: "day", groupBy: "operator" }),
    refetchInterval: TRAFFIC_REFRESH_MS,
  });

  return (
    <Panel
      title="Traffic by Operator (Last 7 Days)"
      to="/traffic"
      loading={traffic.isPending}
      error={failedToLoad(traffic)}
      minHeight={200}
      alignTop
    >
      {traffic.data && (
        <Box
          sx={{
            alignSelf: "stretch",
            width: "100%",
            minHeight: 168,
            display: "flex",
            flexDirection: "column",
          }}
        >
          {aggregation === false && traffic.data.rows.length === 0 ? (
            <AggregationOff />
          ) : (
            <>
              <Box sx={{ flex: 1, minHeight: 0 }}>
                <TrafficChart
                  rows={traffic.data.rows}
                  start={traffic.data.start}
                  end={traffic.data.end}
                  step="day"
                  mode="operator"
                  compact
                />
              </Box>
            </>
          )}
        </Box>
      )}
    </Panel>
  );
}

export default function Dashboard() {
  const auth = useAuth();
  const theme = useTheme();
  const wide = useMediaQuery(theme.breakpoints.up("lg"));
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
    refetchInterval: DASHBOARD_REFRESH_MS,
  });

  const samples = metrics.data ?? [];
  const metricsLoading = metrics.isPending;
  const metricsFailed = failedToLoad(metrics);
  const aggregation = status.data?.user_plane_aggregation;
  const encryptionKey = ENCRYPTION_KEYS[status.data?.encryption_key ?? ""];
  const locked = status.data?.encryption_locked === true;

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

  return (
    <Box component="section" aria-labelledby="dashboard-title">
      <PageHeader id="dashboard-title" title="Dashboard" />

      <Section title="Overview" first>
        <Grid size={TILE}>
          <KpiCard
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
          <KpiCard
            title="Operators"
            hint="Operators configured in Ella MOCN."
            to="/operators"
            loading={operatorList.isPending}
            error={failedToLoad(operatorList)}
            value={count(operatorList.data?.length)}
          />
        </Grid>
        <Grid size={TILE}>
          <KpiCard
            title="UE Connections"
            hint="Devices connected through Ella MOCN, across every operator: one per active phone, over 4G (S1) or 5G (NG)."
            loading={metricsLoading}
            error={metricsFailed}
            value={count(ueConnections)}
          />
        </Grid>
      </Section>

      <Section title="Operators">
        <Grid size={{ xs: 12, lg: auth.can("traffic:read") ? 6 : 12 }}>
          <Panel
            title="Core Network Nodes and UE Connections"
            to="/operators"
            loading={operatorList.isPending}
            error={failedToLoad(operatorList)}
            alignTop
          >
            <OperatorsTable operators={operators} fit={wide} />
          </Panel>
        </Grid>
        {auth.can("traffic:read") && (
          <Grid size={{ xs: 12, lg: 6 }}>
            <TrafficPanel aggregation={aggregation} />
          </Grid>
        )}
      </Section>

      <Section title="System">
        <Grid size={12}>
          <Card sx={{ borderRadius: 3, boxShadow: 2, p: 2 }}>
            {metricsLoading ? (
              <Skeleton variant="rounded" height={40} />
            ) : metricsFailed ? (
              <Typography variant="body2" color="error">
                Failed to load data.
              </Typography>
            ) : (
              <Grid container spacing={2} component="dl" sx={{ m: 0 }}>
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
                    : formatUptime(metrics.dataUpdatedAt / 1000 - startedAt)}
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
                  hint="Whether Ella MOCN can relay operators' user traffic. Each operator then turns it on or off."
                >
                  {aggregation === undefined
                    ? "N/A"
                    : aggregation
                      ? "On"
                      : "Off"}
                </SystemItem>
                <SystemItem
                  label="Datapath Memory"
                  hint="Kernel memory held by the eBPF tables of the user-plane datapath. Off: user-plane aggregation is off, so the datapath is not loaded."
                >
                  {aggregation === false
                    ? "Off"
                    : datapathMemory === undefined
                      ? "N/A"
                      : formatBytes(datapathMemory)}
                </SystemItem>
                <SystemItem
                  label="Encryption Key"
                  hint={
                    locked
                      ? LOCKED_HINT
                      : (encryptionKey?.hint ??
                        "Where the encryption key of this MOCN is.")
                  }
                >
                  {locked ? (
                    <Box component="span" sx={{ color: "error.main" }}>
                      Locked
                    </Box>
                  ) : (
                    (encryptionKey?.label ?? "N/A")
                  )}
                </SystemItem>
              </Grid>
            )}
          </Card>
        </Grid>
      </Section>
    </Box>
  );
}
