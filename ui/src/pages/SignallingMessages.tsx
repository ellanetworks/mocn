import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Alert,
  Autocomplete,
  Box,
  Button,
  FormControlLabel,
  IconButton,
  MenuItem,
  Skeleton,
  Switch,
  TextField,
  Tooltip,
  Typography,
  useMediaQuery,
} from "@mui/material";
import { useTheme } from "@mui/material/styles";
import {
  DataGrid,
  type GridColDef,
  type GridPaginationModel,
} from "@mui/x-data-grid";
import DeleteOutlineIcon from "@mui/icons-material/DeleteOutlined";
import EastIcon from "@mui/icons-material/East";
import EditIcon from "@mui/icons-material/Edit";
import PauseIcon from "@mui/icons-material/Pause";
import PlayArrowIcon from "@mui/icons-material/PlayArrow";
import WestIcon from "@mui/icons-material/West";
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import ConfirmDialog from "@/components/ConfirmDialog";
import EmptyState from "@/components/EmptyState";
import OneLine from "@/components/OneLine";
import Peers from "@/components/Peers";
import PageHeader from "@/components/PageHeader";
import ProtocolChip from "@/components/ProtocolChip";
import QueryAlert from "@/components/QueryAlert";
import SignallingMessagePanel from "@/components/SignallingMessagePanel";
import SignallingMessageSettingsDialog, {
  formatBytes,
  SETTINGS_QUERY_KEY,
} from "@/components/SignallingMessageSettingsDialog";
import TimeRangePicker, {
  EMPTY_TIME_RANGE,
  timeRangeFilter,
  timeRangeParams,
  type TimeRangeValue,
} from "@/components/TimeRangePicker";
import { useAuth } from "@/contexts/AuthContext";
import { errorMessage, useSnackbar } from "@/contexts/SnackbarContext";
import { listOperators } from "@/queries/operators";
import { listAllRadios, radioLabel, type Radio } from "@/queries/radios";
import {
  clearSignallingMessages,
  getSignallingMessageSettings,
  listSignallingMessages,
  updateSignallingMessageSettings,
  type SignallingMessage,
} from "@/queries/signalling_messages";
import { formatPreciseTimestamp } from "@/utils/dates";
import { GRID_SX } from "@/utils/layout";
import {
  ALL_MESSAGE_TYPES,
  FLOW_FILTERS,
  flowOf,
  MESSAGE_TYPES_BY_PROTOCOL,
  messageTypeProtocol,
  operatorsOf,
  radiosOf,
  type Flow,
} from "@/utils/signallingMessages";

export const SIGNALLING_MESSAGES_REFRESH_MS = 3000;

const gridSx = {
  ...GRID_SX,
  "& .MuiDataGrid-cell": {
    ...GRID_SX["& .MuiDataGrid-cell"],
    display: "flex",
    alignItems: "center",
  },
  "& .MuiDataGrid-cell:focus, & .MuiDataGrid-cell:focus-within": {
    outline: "none",
  },
};

function usePageVisible() {
  const [visible, setVisible] = useState(
    typeof document === "undefined" ? true : !document.hidden,
  );
  useEffect(() => {
    const onChange = () => setVisible(!document.hidden);
    document.addEventListener("visibilitychange", onChange);
    return () => document.removeEventListener("visibilitychange", onChange);
  }, []);
  return visible;
}

const FLOW_HELP: Record<Flow, string> = {
  uplink: "Radio to operator",
  downlink: "Operator to radio",
};

function FlowCell({ flow }: { flow: Flow }) {
  const Icon = flow === "uplink" ? EastIcon : WestIcon;
  return (
    <Tooltip title={FLOW_HELP[flow]}>
      <Box
        sx={{
          width: "100%",
          display: "flex",
          justifyContent: "center",
          lineHeight: 0,
        }}
      >
        <Icon
          fontSize="small"
          aria-hidden
          sx={{ color: flow === "uplink" ? "success.main" : "info.main" }}
        />
      </Box>
    </Tooltip>
  );
}

const COLUMNS: GridColDef<SignallingMessage>[] = [
  {
    field: "timestamp",
    headerName: "Timestamp",
    flex: 0.9,
    minWidth: 200,
    renderCell: ({ row }) => (
      <OneLine title={formatPreciseTimestamp(row.timestamp)} />
    ),
  },
  {
    field: "protocol",
    headerName: "Protocol",
    width: 120,
    renderCell: ({ row }) => <ProtocolChip protocol={row.protocol} />,
  },
  {
    field: "message_type",
    headerName: "Message Type",
    flex: 1,
    minWidth: 200,
    renderCell: ({ row }) => <OneLine title={row.message_type} />,
  },
  {
    field: "radio",
    headerName: "Radio",
    description:
      "The radios the message was exchanged with, or Ella MOCN when Ella MOCN sent it or answered it itself.",
    flex: 0.8,
    minWidth: 140,
    renderCell: ({ row }) => <Peers peers={radiosOf(row)} noun="radios" />,
  },
  {
    field: "flow",
    headerName: "Direction",
    width: 100,
    align: "center",
    headerAlign: "center",
    renderCell: ({ row }) => <FlowCell flow={flowOf(row)} />,
  },
  {
    field: "operator",
    headerName: "Operator",
    description:
      "The operators the message was exchanged with, or Ella MOCN when Ella MOCN sent it or answered it itself.",
    flex: 0.8,
    minWidth: 140,
    renderCell: ({ row }) => <Peers peers={operatorsOf(row)} />,
  },
];

const HIDDEN_ON_PHONE = { timestamp: false, protocol: false };

const radioOption = (radio: Radio) =>
  radio.name ?? radioLabel(radio, radio.ref ?? "");

export default function SignallingMessages() {
  const theme = useTheme();
  const phone = useMediaQuery(theme.breakpoints.down("sm"));
  const auth = useAuth();
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  const visible = usePageVisible();
  const canRead = auth.can("signalling_message:read");
  const canUpdate = auth.can("signalling_message:update");

  const [params, setParams] = useSearchParams();
  const radio = params.get("radio") ?? "";
  const operator = params.get("operator") ?? "";
  const openedParam = params.get("message");
  const opened = openedParam === null ? undefined : Number(openedParam);

  const [protocol, setProtocol] = useState("");
  const [flow, setFlow] = useState<Flow | "">("");
  const [messageType, setMessageType] = useState("");
  const [timeRange, setTimeRange] = useState<TimeRangeValue>(EMPTY_TIME_RANGE);
  const [live, setLive] = useState(true);
  const [editing, setEditing] = useState(false);
  const [clearing, setClearing] = useState(false);

  const messageTypes = MESSAGE_TYPES_BY_PROTOCOL[protocol] ?? ALL_MESSAGE_TYPES;
  const effectiveType = messageTypes.includes(messageType) ? messageType : "";

  const setParam = useCallback(
    (key: string, value: string) =>
      setParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          if (value) next.set(key, value);
          else next.delete(key);
          return next;
        },
        { replace: true },
      ),
    [setParams],
  );

  const radios = useQuery({
    queryKey: ["radios", "all"],
    queryFn: listAllRadios,
    refetchInterval: 10_000,
  });
  const operators = useQuery({
    queryKey: ["operators"],
    queryFn: listOperators,
  });

  const radioOptions = useMemo(() => {
    const listed = (radios.data ?? []).filter((r) => r.ref);
    return radio && !listed.some((r) => r.ref === radio)
      ? [{ ref: radio } as Radio, ...listed]
      : listed;
  }, [radios.data, radio]);
  const operatorOptions = useMemo(() => {
    const names = (operators.data ?? []).map((o) => o.name);
    return operator && !names.includes(operator) ? [operator, ...names] : names;
  }, [operators.data, operator]);

  const filter = useMemo(
    () => ({
      protocol: protocol || undefined,
      flow: flow || undefined,
      messageType: effectiveType || undefined,
      radio: radio || undefined,
      operator: operator || undefined,
    }),
    [protocol, flow, effectiveType, radio, operator],
  );
  const time = useMemo(() => timeRangeFilter(timeRange), [timeRange]);
  const filterKey = JSON.stringify([filter, time]);
  const [pagination, setPagination] = useState<GridPaginationModel>({
    page: 0,
    pageSize: 25,
  });
  const [paginatedKey, setPaginatedKey] = useState(filterKey);
  if (paginatedKey !== filterKey) {
    setPaginatedKey(filterKey);
    setPagination((p) => (p.page === 0 ? p : { ...p, page: 0 }));
  }
  const filtered =
    Object.values(filter).some((v) => v !== undefined) ||
    Object.keys(time).length > 0;

  const messages = useQuery({
    queryKey: ["signalling-messages", "list", filter, time, pagination],
    queryFn: () =>
      listSignallingMessages({
        page: pagination.page + 1,
        perPage: pagination.pageSize,
        filter: { ...filter, ...timeRangeParams(time) },
      }),
    placeholderData: keepPreviousData,
    refetchInterval: live && visible ? SIGNALLING_MESSAGES_REFRESH_MS : false,
  });

  const settings = useQuery({
    queryKey: SETTINGS_QUERY_KEY,
    queryFn: getSignallingMessageSettings,
  });
  const recording = settings.data?.enabled ?? true;

  const toggle = useMutation({
    mutationFn: (enabled: boolean) =>
      updateSignallingMessageSettings({
        enabled,
        retention_days: settings.data!.retention_days,
        max_size_gb: settings.data!.max_size_gb,
      }),
    onSuccess: (updated) => {
      queryClient.setQueryData(SETTINGS_QUERY_KEY, updated);
      showSnackbar(
        updated.enabled
          ? "Signalling messages will be recorded."
          : "Signalling messages will no longer be recorded.",
        "success",
      );
    },
    onError: (error) =>
      showSnackbar(
        `Failed to update the recording: ${errorMessage(error)}`,
        "error",
      ),
  });

  const clear = useMutation({
    mutationFn: clearSignallingMessages,
    onSuccess: () => {
      setClearing(false);
      setParam("message", "");
      void queryClient.invalidateQueries({
        queryKey: ["signalling-messages"],
      });
      showSnackbar("All signalling messages cleared successfully.", "success");
    },
    onError: (error) => {
      setClearing(false);
      showSnackbar(
        `Failed to clear the signalling messages: ${errorMessage(error)}`,
        "error",
      );
    },
  });

  const shown = messages.data?.items.find((m) => m.id === opened);
  const closePanel = useCallback(() => setParam("message", ""), [setParam]);

  return (
    <Box component="section" aria-labelledby="signalling-messages-title">
      <PageHeader
        id="signalling-messages-title"
        title="Signalling Messages"
        parent={{ label: "Radios", to: "/radios" }}
        description="Review the S1AP (4G) and NGAP (5G) messages this Ella MOCN node relayed between radios and operators, and those it exchanged with them itself. These are useful for troubleshooting."
      />

      <Box
        sx={{
          display: "flex",
          flexWrap: "wrap",
          gap: 1.5,
          alignItems: "center",
          mb: 2,
        }}
      >
        <TimeRangePicker value={timeRange} onChange={setTimeRange} />
        <Autocomplete
          options={radioOptions}
          value={radioOptions.find((r) => r.ref === radio) ?? null}
          onChange={(_, value) => setParam("radio", value?.ref ?? "")}
          getOptionLabel={radioOption}
          getOptionKey={(r) => r.ref ?? ""}
          isOptionEqualToValue={(a, b) => a.ref === b.ref}
          size="small"
          sx={{ flex: "1 1 150px", minWidth: 130 }}
          renderInput={(p) => (
            <TextField {...p} label="Radio" placeholder="All radios" />
          )}
        />
        <Autocomplete
          options={operatorOptions}
          value={operator || null}
          onChange={(_, value) => setParam("operator", value ?? "")}
          size="small"
          sx={{ flex: "1 1 150px", minWidth: 130 }}
          renderInput={(p) => (
            <TextField {...p} label="Operator" placeholder="All operators" />
          )}
        />
        <Autocomplete
          options={messageTypes}
          value={effectiveType || null}
          onChange={(_, value) => setMessageType(value ?? "")}
          size="small"
          sx={{ flex: "2 1 240px", minWidth: 200 }}
          slotProps={{
            popper: {
              placement: "bottom-start",
              sx: {
                width: "max-content !important",
                minWidth: 300,
                maxWidth: "calc(100vw - 32px)",
              },
            },
          }}
          renderOption={({ key, ...props }, option) => {
            const of = protocol ? "" : messageTypeProtocol(option);
            return (
              <Box
                component="li"
                key={key}
                {...props}
                sx={{
                  display: "flex",
                  justifyContent: "space-between",
                  gap: 2,
                }}
              >
                <Box component="span" sx={{ overflowWrap: "anywhere" }}>
                  {option}
                </Box>
                {of && (
                  <Typography variant="caption" color="textSecondary">
                    {of}
                  </Typography>
                )}
              </Box>
            );
          }}
          renderInput={(p) => (
            <TextField
              {...p}
              label="Message Type"
              placeholder="All"
              title={effectiveType}
            />
          )}
        />
        <TextField
          select
          size="small"
          label="Protocol"
          value={protocol}
          onChange={(e) => setProtocol(e.target.value)}
          sx={{ flex: "0 0 auto", minWidth: 120 }}
        >
          <MenuItem value="">All</MenuItem>
          <MenuItem value="S1AP">S1AP (4G)</MenuItem>
          <MenuItem value="NGAP">NGAP (5G)</MenuItem>
        </TextField>
        <TextField
          select
          size="small"
          label="Direction"
          value={flow}
          onChange={(e) => setFlow(e.target.value as Flow | "")}
          sx={{ flex: "0 0 auto", minWidth: 150 }}
        >
          <MenuItem value="">All</MenuItem>
          {(Object.keys(FLOW_FILTERS) as Flow[]).map((f) => (
            <MenuItem key={f} value={f}>
              {FLOW_FILTERS[f].label}
            </MenuItem>
          ))}
        </TextField>
      </Box>

      <Box sx={{ display: "flex", alignItems: "center", gap: 2, mb: 2 }}>
        <Button
          variant={live ? "outlined" : "contained"}
          size="small"
          startIcon={live ? <PauseIcon /> : <PlayArrowIcon />}
          onClick={() => {
            if (!live) void messages.refetch();
            setLive(!live);
          }}
        >
          {live ? "Pause" : "Live"}
        </Button>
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
        <Box sx={{ flex: 1 }} />
        <FormControlLabel
          control={
            <Switch
              size="small"
              checked={recording}
              onChange={(_, checked) => toggle.mutate(checked)}
              disabled={!canUpdate || toggle.isPending || !settings.data}
              slotProps={{
                input: { "aria-label": "record signalling messages" },
              }}
            />
          }
          label={
            <Typography variant="body2" color="textSecondary">
              Record messages
            </Typography>
          }
          sx={{ mr: 0 }}
        />
        <Typography
          variant="body2"
          color="textSecondary"
          sx={{ display: "flex", alignItems: "center", gap: 0.5 }}
        >
          Retention:{" "}
          <strong>
            {settings.data
              ? `${settings.data.retention_days} days, up to ${settings.data.max_size_gb} GiB`
              : "…"}
          </strong>
          {settings.data &&
            ` (${formatBytes(settings.data.stored_bytes)} stored)`}
          {canUpdate && (
            <IconButton
              aria-label="edit signalling message retention"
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

      {!recording && (
        <Alert severity="info" sx={{ mb: 2 }}>
          Signalling messages are not being recorded. Messages already stored
          are kept until the retention removes them.
        </Alert>
      )}

      <QueryAlert query={messages} subject="signalling messages" />
      {messages.isPending && <Skeleton variant="rounded" height={120} />}
      {messages.data &&
        (messages.data.total_count === 0 ? (
          filtered ? (
            <EmptyState
              primaryText="No signalling messages match the selected filters"
              secondaryText="Try clearing the time, radio, operator, message type, protocol or direction filters."
            />
          ) : (
            <EmptyState
              primaryText="No signalling messages yet"
              secondaryText={
                recording
                  ? "The S1AP and NGAP messages Ella MOCN relays will appear here."
                  : "Recording is off."
              }
            />
          )
        ) : (
          <DataGrid<SignallingMessage>
            aria-label="Signalling messages"
            density="compact"
            rows={messages.data.items}
            columns={COLUMNS}
            columnVisibilityModel={phone ? HIDDEN_ON_PHONE : {}}
            paginationMode="server"
            rowCount={
              messages.data.total_count_capped ? -1 : messages.data.total_count
            }
            paginationMeta={{
              hasNextPage: messages.data.items.length === pagination.pageSize,
            }}
            localeText={{
              paginationDisplayedRows: ({ from, to, count }) =>
                `${from.toLocaleString()}–${to.toLocaleString()} of ${
                  count === -1
                    ? `${messages.data.total_count.toLocaleString()}+`
                    : count.toLocaleString()
                }`,
            }}
            paginationModel={pagination}
            onPaginationModelChange={setPagination}
            pageSizeOptions={[25, 50, 100]}
            onRowClick={
              canRead
                ? ({ row }) => setParam("message", String(row.id))
                : undefined
            }
            onCellKeyDown={({ row }, event) => {
              if (canRead && event.key === "Enter") {
                setParam("message", String(row.id));
              }
            }}
            rowSelectionModel={{
              type: "include",
              ids: new Set(opened !== undefined && canRead ? [opened] : []),
            }}
            disableColumnSorting
            disableColumnFilter
            disableColumnMenu
            disableVirtualization
            autoHeight
            sx={{
              ...gridSx,
              "& .MuiDataGrid-row:hover": {
                cursor: canRead ? "pointer" : "default",
              },
              "& .MuiDataGrid-row.Mui-selected .MuiDataGrid-cell": {
                fontWeight: 500,
              },
            }}
          />
        ))}

      {canRead && (
        <SignallingMessagePanel
          open={opened !== undefined}
          id={opened}
          title={shown?.message_type}
          protocol={shown?.protocol}
          onClose={closePanel}
        />
      )}
      {editing && settings.data && (
        <SignallingMessageSettingsDialog
          settings={settings.data}
          onClose={() => setEditing(false)}
        />
      )}
      {clearing && (
        <ConfirmDialog
          title="Clear All Signalling Messages"
          description="Delete all the signalling messages this Ella MOCN node stored? This cannot be undone."
          confirmLabel="Clear All"
          pending={clear.isPending}
          onConfirm={() => clear.mutate()}
          onClose={() => setClearing(false)}
        />
      )}
    </Box>
  );
}
