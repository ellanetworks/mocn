import { useCallback, useMemo, useState } from "react";
import {
  Autocomplete,
  Box,
  Button,
  IconButton,
  Link,
  MenuItem,
  Skeleton,
  TextField,
  Typography,
  useMediaQuery,
} from "@mui/material";
import { useTheme } from "@mui/material/styles";
import { DataGrid, type GridColDef } from "@mui/x-data-grid";
import DeleteOutlineIcon from "@mui/icons-material/DeleteOutlined";
import EditIcon from "@mui/icons-material/Edit";
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { Link as RouterLink, useSearchParams } from "react-router-dom";
import ConfirmDialog from "@/components/ConfirmDialog";
import EmptyState from "@/components/EmptyState";
import OneLine from "@/components/OneLine";
import PageHeader from "@/components/PageHeader";
import QueryAlert from "@/components/QueryAlert";
import TimeRangePicker, {
  CUSTOM_RANGE,
  DAILY_RANGES,
  type TimeRangeValue,
} from "@/components/TimeRangePicker";
import TrafficChart, {
  AggregationOff,
  TrafficTotals,
} from "@/components/TrafficChart";
import TrafficSettingsDialog from "@/components/TrafficSettingsDialog";
import { useAuth } from "@/contexts/AuthContext";
import { errorMessage, useSnackbar } from "@/contexts/SnackbarContext";
import { listOperators } from "@/queries/operators";
import {
  listAllRadios,
  radioLabel,
  radioPath,
  type Radio,
} from "@/queries/radios";
import { getStatus } from "@/queries/status";
import {
  clearTraffic,
  getTraffic,
  getTrafficSettings,
  TRAFFIC_QUERY_KEY,
  TRAFFIC_REFRESH_MS,
  TRAFFIC_SETTINGS_QUERY_KEY,
  type TrafficGroup,
  type TrafficRow,
} from "@/queries/traffic";
import { GRID_SX } from "@/utils/layout";
import { operatorPath } from "@/utils/operators";
import {
  DEFAULT_TRAFFIC_RANGE,
  formatTraffic,
  operatorLabel,
  plmnLabel,
  stepFor,
  totalBytes,
  trafficRange,
} from "@/utils/traffic";

const gridSx = {
  ...GRID_SX,
  "& .MuiDataGrid-cell": {
    ...GRID_SX["& .MuiDataGrid-cell"],
    display: "flex",
    alignItems: "center",
  },
};

const linkSx = { color: "link", textDecoration: "underline" };

const GROUPS: { value: Exclude<TrafficGroup, "none">; label: string }[] = [
  { value: "operator", label: "Operator" },
  { value: "plmn", label: "PLMN" },
  { value: "radio", label: "Radio" },
];

type Row = TrafficRow & { id: string; total: number };

const rowID = (row: TrafficRow) =>
  [row.operator?.id, row.plmn && plmnLabel(row.plmn), row.radio?.ref]
    .filter((v) => v !== undefined)
    .join("/");

function OperatorCell({ row }: { row: TrafficRow }) {
  if (!row.operator) return null;
  const label = operatorLabel(row.operator);
  if (row.operator.deleted) return <OneLine title={label} />;
  return (
    <OneLine title={label}>
      <Link
        component={RouterLink}
        to={operatorPath(row.operator.name)}
        variant="body2"
        sx={linkSx}
      >
        {label}
      </Link>
    </OneLine>
  );
}

function RadioCell({ row }: { row: TrafficRow }) {
  if (!row.radio) return null;
  const label = row.radio.name ?? row.radio.ref;
  return (
    <OneLine title={label}>
      <Link
        component={RouterLink}
        to={radioPath(row.radio.ref)}
        variant="body2"
        sx={linkSx}
      >
        {label}
      </Link>
    </OneLine>
  );
}

const bytesColumn = (
  field: "downlink_bytes" | "uplink_bytes" | "total",
  headerName: string,
): GridColDef<Row> => ({
  field,
  headerName,
  type: "number",
  flex: 0.6,
  minWidth: 120,
  valueFormatter: (value: number) => formatTraffic(value),
});

const columnsFor = (group: TrafficGroup): GridColDef<Row>[] => {
  const name: GridColDef<Row>[] =
    group === "radio"
      ? [
          {
            field: "radio",
            headerName: "Radio",
            flex: 1,
            minWidth: 160,
            sortable: false,
            renderCell: ({ row }) => <RadioCell row={row} />,
          },
        ]
      : group === "plmn"
        ? [
            {
              field: "plmn",
              headerName: "PLMN",
              flex: 0.6,
              minWidth: 110,
              sortable: false,
              renderCell: ({ row }) => (
                <OneLine title={row.plmn ? plmnLabel(row.plmn) : ""} />
              ),
            },
            {
              field: "operator",
              headerName: "Operator",
              flex: 1,
              minWidth: 160,
              sortable: false,
              renderCell: ({ row }) => <OperatorCell row={row} />,
            },
          ]
        : [
            {
              field: "operator",
              headerName: "Operator",
              flex: 1,
              minWidth: 160,
              sortable: false,
              renderCell: ({ row }) => <OperatorCell row={row} />,
            },
          ];
  return [
    ...name,
    bytesColumn("downlink_bytes", "Downlink"),
    bytesColumn("uplink_bytes", "Uplink"),
    bytesColumn("total", "Total"),
  ];
};

const radioOption = (radio: Radio) =>
  radio.name ?? radioLabel(radio, radio.ref ?? "");

export default function Traffic() {
  const theme = useTheme();
  const phone = useMediaQuery(theme.breakpoints.down("sm"));
  const auth = useAuth();
  const canUpdate = auth.can("traffic:update");
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  const [params, setParams] = useSearchParams();
  const [editing, setEditing] = useState(false);
  const [clearing, setClearing] = useState(false);

  const operator = params.get("operator") ?? "";
  const plmn = params.get("plmn") ?? "";
  const radio = params.get("radio") ?? "";
  const group = (GROUPS.find((g) => g.value === params.get("group_by"))
    ?.value ?? "operator") as TrafficGroup;
  const timeRange: TimeRangeValue = {
    preset: params.get("range") ?? DEFAULT_TRAFFIC_RANGE,
    from: params.get("from") ?? "",
    to: params.get("to") ?? "",
  };

  const setParam = useCallback(
    (values: Record<string, string>) =>
      setParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          for (const [key, value] of Object.entries(values)) {
            if (value) next.set(key, value);
            else next.delete(key);
          }
          return next;
        },
        { replace: true },
      ),
    [setParams],
  );

  const setTimeRange = (value: TimeRangeValue) =>
    setParam({
      range: value.preset === DEFAULT_TRAFFIC_RANGE ? "" : value.preset,
      from: value.preset === CUSTOM_RANGE ? value.from : "",
      to: value.preset === CUSTOM_RANGE ? value.to : "",
    });

  const { start, end } = trafficRange(timeRange);
  const step = stepFor(start, end);
  const filter = {
    operator: operator || undefined,
    plmn: plmn || undefined,
    radio: radio || undefined,
  };

  const status = useQuery({ queryKey: ["status"], queryFn: getStatus });
  const operators = useQuery({
    queryKey: ["operators"],
    queryFn: listOperators,
  });
  const radios = useQuery({
    queryKey: ["radios", "all"],
    queryFn: listAllRadios,
  });
  const settings = useQuery({
    queryKey: TRAFFIC_SETTINGS_QUERY_KEY,
    queryFn: getTrafficSettings,
  });

  const series = useQuery({
    queryKey: [...TRAFFIC_QUERY_KEY, "series", start, end, step, filter],
    queryFn: () => getTraffic({ start, end, step, groupBy: "none", ...filter }),
    placeholderData: keepPreviousData,
    refetchInterval: TRAFFIC_REFRESH_MS,
  });
  const totals = useQuery({
    queryKey: [...TRAFFIC_QUERY_KEY, "totals", start, end, group, filter],
    queryFn: () => getTraffic({ start, end, groupBy: group, ...filter }),
    placeholderData: keepPreviousData,
    refetchInterval: TRAFFIC_REFRESH_MS,
  });

  const clear = useMutation({
    mutationFn: clearTraffic,
    onSuccess: () => {
      setClearing(false);
      void queryClient.invalidateQueries({ queryKey: TRAFFIC_QUERY_KEY });
      showSnackbar("All traffic history cleared successfully.", "success");
    },
    onError: (error) => {
      setClearing(false);
      showSnackbar(
        `Failed to clear the traffic history: ${errorMessage(error)}`,
        "error",
      );
    },
  });

  const operatorOptions = useMemo(() => {
    const names = (operators.data ?? []).map((o) => o.name);
    return operator && !names.includes(operator) ? [operator, ...names] : names;
  }, [operators.data, operator]);

  const plmnOptions = useMemo(() => {
    const out = (operators.data ?? [])
      .filter((o) => !operator || o.name === operator)
      .flatMap((o) =>
        o.plmns.map((p) => ({
          value: `${p.mcc}${p.mnc}`,
          label: `${plmnLabel(p)} (${o.name})`,
        })),
      );
    return plmn && !out.some((p) => p.value === plmn)
      ? [{ value: plmn, label: plmn }, ...out]
      : out;
  }, [operators.data, operator, plmn]);

  const radioOptions = useMemo(() => {
    const listed = (radios.data ?? []).filter((r) => r.ref);
    return radio && !listed.some((r) => r.ref === radio)
      ? [{ ref: radio } as Radio, ...listed]
      : listed;
  }, [radios.data, radio]);

  const rows: Row[] = useMemo(
    () =>
      (totals.data?.rows ?? [])
        .map((r) => ({ ...r, id: rowID(r), total: totalBytes(r) }))
        .sort((a, b) => b.total - a.total),
    [totals.data],
  );

  const filtered = Boolean(operator || plmn || radio);
  const idle =
    status.data?.user_plane_aggregation === false &&
    series.data?.rows.length === 0 &&
    totals.data?.rows.length === 0;
  const scope =
    [
      operator,
      plmnOptions.find((p) => p.value === plmn)?.label.split(" ")[0],
      radio && radioOptions.find((r) => r.ref === radio)
        ? radioOption(radioOptions.find((r) => r.ref === radio)!)
        : radio,
    ]
      .filter(Boolean)
      .join(", ") || "all operators";

  return (
    <Box component="section" aria-labelledby="traffic-title">
      <PageHeader
        id="traffic-title"
        title="Traffic"
        description="Review the user-plane traffic Ella MOCN relayed for each operator, PLMN and radio."
      />

      <Box
        sx={{
          display: "flex",
          flexWrap: "wrap",
          gap: 1.5,
          alignItems: "center",
          mb: 3,
        }}
      >
        <TimeRangePicker
          value={timeRange}
          onChange={setTimeRange}
          ranges={DAILY_RANGES}
          allowAnyTime={false}
        />
        <Autocomplete
          options={operatorOptions}
          value={operator || null}
          onChange={(_, value) => setParam({ operator: value ?? "", plmn: "" })}
          size="small"
          sx={{ flex: "1 1 150px", minWidth: 150, maxWidth: 260 }}
          renderInput={(p) => (
            <TextField {...p} label="Operator" placeholder="All operators" />
          )}
        />
        <TextField
          select
          size="small"
          label="PLMN"
          value={plmn}
          onChange={(e) => setParam({ plmn: e.target.value })}
          sx={{ flex: "0 1 auto", minWidth: 150 }}
        >
          <MenuItem value="">All</MenuItem>
          {plmnOptions.map((p) => (
            <MenuItem key={p.value} value={p.value}>
              {p.label}
            </MenuItem>
          ))}
        </TextField>
        <Autocomplete
          options={radioOptions}
          value={radioOptions.find((r) => r.ref === radio) ?? null}
          onChange={(_, value) => setParam({ radio: value?.ref ?? "" })}
          getOptionLabel={radioOption}
          getOptionKey={(r) => r.ref ?? ""}
          isOptionEqualToValue={(a, b) => a.ref === b.ref}
          size="small"
          sx={{ flex: "1 1 150px", minWidth: 150, maxWidth: 260 }}
          renderInput={(p) => (
            <TextField {...p} label="Radio" placeholder="All radios" />
          )}
        />
        <Box sx={{ flex: 1 }} />
        <Box sx={{ display: "flex", alignItems: "center", gap: 1 }}>
          {canUpdate && (
            <Button
              variant="outlined"
              color="error"
              size="small"
              startIcon={<DeleteOutlineIcon />}
              onClick={() => setClearing(true)}
            >
              Clear All
            </Button>
          )}
          <Typography
            variant="body2"
            color="textSecondary"
            sx={{ display: "flex", alignItems: "center", gap: 0.5 }}
          >
            Retention:{" "}
            <strong>
              {settings.data ? `${settings.data.retention_days} days` : "…"}
            </strong>
            {canUpdate && (
              <IconButton
                aria-label="edit traffic retention"
                size="small"
                color="primary"
                onClick={() => setEditing(true)}
                disabled={!settings.data}
              >
                <EditIcon fontSize="small" />
              </IconButton>
            )}
          </Typography>
        </Box>
      </Box>

      {idle ? (
        <AggregationOff minHeight={300} />
      ) : (
        <>
          <QueryAlert query={series} subject="traffic" />
          {series.isPending && <Skeleton variant="rounded" height={300} />}
          {series.data && (
            <Box sx={{ mb: 3 }}>
              <Box
                sx={{
                  display: "flex",
                  flexWrap: "wrap",
                  alignItems: "baseline",
                  justifyContent: "space-between",
                  gap: 1,
                  mb: 1,
                }}
              >
                <Typography variant="h6" component="h2">
                  {step === "hour" ? "Hourly" : "Daily"} traffic ({scope})
                </Typography>
                <TrafficTotals rows={series.data.rows} />
              </Box>
              <TrafficChart
                rows={series.data.rows}
                start={series.data.start}
                end={series.data.end}
                step={step}
                height={300}
              />
            </Box>
          )}

          <Box
            sx={{
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              gap: 2,
              mb: 2,
            }}
          >
            <Typography variant="h6" component="h2" id="traffic-totals-title">
              Totals
            </Typography>
            <TextField
              select
              size="small"
              label="Group by"
              value={group}
              onChange={(e) =>
                setParam({
                  group_by: e.target.value === "operator" ? "" : e.target.value,
                })
              }
              sx={{ minWidth: 150 }}
            >
              {GROUPS.map((g) => (
                <MenuItem key={g.value} value={g.value}>
                  {g.label}
                </MenuItem>
              ))}
            </TextField>
          </Box>

          <QueryAlert query={totals} subject="traffic" />
          {totals.isPending && <Skeleton variant="rounded" height={120} />}
          {totals.data &&
            (rows.length === 0 ? (
              <EmptyState
                primaryText={
                  filtered
                    ? "No traffic matches the selected filters"
                    : "No traffic in this time range"
                }
                secondaryText={
                  filtered
                    ? "Try another time range, or clear the operator, PLMN or radio filters."
                    : "The user-plane traffic Ella MOCN relays will appear here."
                }
              />
            ) : (
              <DataGrid<Row>
                aria-labelledby="traffic-totals-title"
                density="compact"
                rows={rows}
                columns={columnsFor(group)}
                columnVisibilityModel={phone ? { uplink_bytes: false } : {}}
                initialState={{
                  pagination: { paginationModel: { pageSize: 25 } },
                }}
                pageSizeOptions={[25, 50, 100]}
                disableColumnFilter
                disableColumnMenu
                disableRowSelectionOnClick
                disableVirtualization
                autoHeight
                sx={gridSx}
              />
            ))}
        </>
      )}

      {editing && settings.data && (
        <TrafficSettingsDialog
          settings={settings.data}
          onClose={() => setEditing(false)}
        />
      )}
      {clearing && (
        <ConfirmDialog
          title="Clear All Traffic History"
          description="Delete all the traffic history? This cannot be undone."
          confirmLabel="Clear All"
          pending={clear.isPending}
          onConfirm={() => clear.mutate()}
          onClose={() => setClearing(false)}
        />
      )}
    </Box>
  );
}
