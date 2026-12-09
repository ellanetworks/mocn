import { useState } from "react";
import {
  Box,
  Button,
  IconButton,
  Link,
  Skeleton,
  Tooltip,
  useMediaQuery,
} from "@mui/material";
import { useTheme } from "@mui/material/styles";
import AddIcon from "@mui/icons-material/Add";
import DeleteIcon from "@mui/icons-material/Delete";
import EditIcon from "@mui/icons-material/Edit";
import ViewIcon from "@mui/icons-material/Visibility";
import { DataGrid, type GridColDef } from "@mui/x-data-grid";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link as RouterLink, useNavigate, useParams } from "react-router-dom";
import ConfirmDialog from "@/components/ConfirmDialog";
import CoreNodeDetailsDialog, {
  type CoreNodeDetails,
  type CoreNodeStatus,
} from "@/components/CoreNodeDetailsDialog";
import StateChip from "@/components/StateChip";
import {
  CoreNodeDialog,
  DeleteDialog,
  EditOverviewDialog,
  EditUserPlaneDialog,
} from "@/components/OperatorDialogs";
import Panel from "@/components/Panel";
import IPsecSection from "@/components/IPsecSection";
import OneLine from "@/components/OneLine";
import PageHeader from "@/components/PageHeader";
import QueryAlert from "@/components/QueryAlert";
import SectionHeader from "@/components/SectionHeader";
import SettingsTable from "@/components/SettingsTable";
import { useAuth } from "@/contexts/AuthContext";
import { errorMessage, useSnackbar } from "@/contexts/SnackbarContext";
import {
  deleteOperator,
  getOperator,
  type AMF,
  type CoreNodeKind,
  type MME,
  type Operator,
  type RadioUEConnections,
} from "@/queries/operators";
import { radioLabel, radioPath } from "@/queries/radios";
import {
  getTraffic,
  TRAFFIC_QUERY_KEY,
  TRAFFIC_REFRESH_MS,
} from "@/queries/traffic";
import { formatTraffic, lastSevenDays } from "@/utils/traffic";
import { formatDateTime } from "@/utils/dates";
import { GRID_SX } from "@/utils/layout";
import {
  CORE_NODE_KIND_LABELS,
  coreNodeKey,
  ENB_IDENTITY_HELP,
  ENB_IDENTITY_LABEL,
  formatAddresses,
  formatAMFOverloadDetail,
  formatGlobalENBID,
  formatGlobalGNBID,
  formatMMEOverloadDetail,
  formatPLMN,
  formatPLMNSupport,
  formatServedGUAMIs,
  formatServedGUMMEIsItem,
  GNB_IDENTITY_HELP,
  GNB_IDENTITY_LABEL,
  operatorPath,
  PWS_HELP,
  USER_PLANE_ADDRESSES_HELP,
  USER_PLANE_INTERFACE_HELP,
  USER_PLANE_REASONS,
  USER_PLANE_STATUS_HELP,
} from "@/utils/operators";

export const OPERATOR_REFRESH_MS = 5000;

const operatorQueryKey = (name: string) => ["operators", "operator", name];

const gridSx = {
  ...GRID_SX,
  "& .MuiDataGrid-cell": {
    ...GRID_SX["& .MuiDataGrid-cell"],
    display: "flex",
    alignItems: "center",
  },
};

const linkSx = { color: "link", textDecoration: "underline" };

type Editing =
  | { type: "overview" }
  | { type: "userPlane" }
  | { type: "add" }
  | { type: "view"; kind: CoreNodeKind; key: string }
  | { type: "edit"; kind: CoreNodeKind; key: string }
  | { type: "delete"; kind: CoreNodeKind; key: string };

interface NodeRow extends CoreNodeDetails {
  id: string;
  key: string;
}

const mmeStatus = ({ status }: MME): CoreNodeStatus | undefined =>
  status && {
    state: status.state,
    since: status.since,
    name: status.mme_name,
    primaryAddress: status.primary_tnl_address,
    servedIDs: status.served_gummeis?.length
      ? status.served_gummeis.map(formatServedGUMMEIsItem).join("; ")
      : undefined,
    capacity: status.relative_mme_capacity,
    ueConnections: status.ue_connections,
    overload: status.overload?.length
      ? formatMMEOverloadDetail(status.overload)
      : undefined,
  };

const amfStatus = ({ status }: AMF): CoreNodeStatus | undefined =>
  status && {
    state: status.state,
    since: status.since,
    name: status.amf_name,
    primaryAddress: status.primary_tnl_address,
    servedIDs: status.served_guamis?.length
      ? formatServedGUAMIs(status.served_guamis, status.unavailable_guamis)
      : undefined,
    plmnSupport: status.plmn_support?.length
      ? formatPLMNSupport(status.plmn_support)
      : undefined,
    capacity: status.relative_amf_capacity,
    ueConnections: status.ue_connections,
    overload: status.overload?.length
      ? formatAMFOverloadDetail(status.overload)
      : undefined,
  };

const NONE = "—";

const mmeRow = (node: MME) => nodeRow("MME", node, mmeStatus(node));

const amfRow = (node: AMF) => nodeRow("AMF", node, amfStatus(node));

const nodeRow = (
  kind: CoreNodeKind,
  node: MME | AMF,
  status: CoreNodeStatus | undefined,
): NodeRow => ({
  id: `${kind} ${coreNodeKey(node)}`,
  key: coreNodeKey(node),
  kind,
  addresses: node.tnl_addresses,
  status,
  label: status?.name ?? `${kind} ${node.tnl_addresses[0] ?? ""}`.trim(),
});

const HIDDEN_ON_PHONE = {
  addresses: false,
  kind: false,
  ue_connections: false,
};

function CoreNodes({
  mmes,
  amfs,
  identity,
  editable,
  onAdd,
  onView,
  onEdit,
  onDelete,
}: {
  mmes: MME[];
  amfs: AMF[];
  identity: Record<CoreNodeKind, boolean>;
  editable: boolean;
  onAdd: () => void;
  onView: (row: NodeRow) => void;
  onEdit: (row: NodeRow) => void;
  onDelete: (row: NodeRow) => void;
}) {
  const theme = useTheme();
  const phone = useMediaQuery(theme.breakpoints.down("sm"));
  const rows: NodeRow[] = [...mmes.map(mmeRow), ...amfs.map(amfRow)];
  const columns: GridColDef<NodeRow>[] = [
    {
      field: "addresses",
      headerName: "Addresses",
      description: "The addresses Ella MOCN uses to reach the node.",
      flex: 0.8,
      minWidth: 150,
      renderCell: ({ row }) => (
        <OneLine title={formatAddresses({ tnl_addresses: row.addresses })} />
      ),
    },
    {
      field: "kind",
      headerName: "Type",
      description:
        "MME: the 4G core, reached over S1. AMF: the 5G core, reached over NG.",
      flex: 0.4,
      minWidth: 100,
      renderCell: ({ row }) => (
        <OneLine title={CORE_NODE_KIND_LABELS[row.kind]} />
      ),
    },
    {
      field: "label",
      headerName: "Name",
      description: "The name the node gave itself.",
      flex: 0.8,
      minWidth: 90,
      renderCell: ({ row }) => <OneLine title={row.label} />,
    },
    {
      field: "ue_connections",
      headerName: "UE Connections",
      description: "Devices connected through this node: one per active phone.",
      flex: 0.5,
      minWidth: 145,
      renderCell: ({ row }) => (
        <OneLine title={row.status ? String(row.status.ueConnections) : NONE} />
      ),
    },
    {
      field: "state",
      headerName: "Status",
      description:
        "Up: connected and ready. Connected: link up, setup not done yet. Disconnected: no link. Setup failed: the node refused the connection.",
      width: 150,
      renderCell: ({ row }) =>
        row.status ? (
          <StateChip
            state={row.status.state}
            hint={`Since ${formatDateTime(row.status.since, { seconds: true })}`}
          />
        ) : (
          NONE
        ),
    },
    {
      field: "actions",
      headerName: "Actions",
      width: editable ? 112 : 56,
      align: "right",
      headerAlign: "right",
      renderCell: ({ row }) => {
        const name = row.addresses.join(", ");
        return (
          <>
            <Tooltip title={`View ${row.kind}`} arrow>
              <IconButton
                size="small"
                aria-label={`View ${row.kind} ${name}`}
                onClick={() => onView(row)}
              >
                <ViewIcon fontSize="small" color="primary" />
              </IconButton>
            </Tooltip>
            {editable && (
              <>
                <Tooltip title={`Edit ${row.kind}`} arrow>
                  <IconButton
                    size="small"
                    aria-label={`Edit ${row.kind} ${name}`}
                    onClick={() => onEdit(row)}
                  >
                    <EditIcon fontSize="small" color="primary" />
                  </IconButton>
                </Tooltip>
                <Tooltip title={`Delete ${row.kind}`} arrow>
                  <IconButton
                    size="small"
                    aria-label={`Delete ${row.kind} ${name}`}
                    onClick={() => onDelete(row)}
                  >
                    <DeleteIcon fontSize="small" color="primary" />
                  </IconButton>
                </Tooltip>
              </>
            )}
          </>
        );
      },
    },
  ];
  const addable = identity.MME || identity.AMF;
  const blocked =
    "Set the 4G or 5G gateway identity first. MMEs need the Global eNB ID, AMFs the Global gNB ID.";

  return (
    <>
      <SectionHeader
        id="core-nodes-title"
        title={`Core Network Nodes (${rows.length})`}
        description="The MMEs and AMFs of this operator's core."
      >
        {editable &&
          (addable ? (
            <Button
              variant="contained"
              color="success"
              startIcon={<AddIcon />}
              onClick={onAdd}
              sx={{ flexShrink: 0 }}
            >
              Add Core Node
            </Button>
          ) : (
            <Tooltip title={blocked} arrow describeChild>
              <Box
                component="span"
                tabIndex={0}
                aria-label={`Add Core Node: ${blocked}`}
                sx={{ flexShrink: 0 }}
              >
                <Button
                  variant="contained"
                  color="success"
                  startIcon={<AddIcon />}
                  disabled
                  tabIndex={-1}
                >
                  Add Core Node
                </Button>
              </Box>
            </Tooltip>
          ))}
      </SectionHeader>
      <DataGrid<NodeRow>
        aria-labelledby="core-nodes-title"
        rows={rows}
        columns={columns}
        columnVisibilityModel={phone ? HIDDEN_ON_PHONE : {}}
        disableColumnSorting
        disableColumnFilter
        disableColumnMenu
        disableRowSelectionOnClick
        disableVirtualization
        hideFooter
        localeText={{ noRowsLabel: "No core network nodes." }}
        autoHeight
        sx={gridSx}
      />
    </>
  );
}

type RadioRow = RadioUEConnections & {
  downlink_bytes: number;
  uplink_bytes: number;
};

const trafficColumn = (
  field: "downlink_bytes" | "uplink_bytes",
  headerName: string,
): GridColDef<RadioRow> => ({
  field,
  headerName,
  description: "Traffic over the last 7 days.",
  flex: 0.5,
  minWidth: 150,
  renderCell: ({ row }) => <OneLine title={formatTraffic(row[field])} />,
});

function useRadioRows(operator: Operator): RadioRow[] {
  const auth = useAuth();
  const { start, end } = lastSevenDays();
  const traffic = useQuery({
    queryKey: [...TRAFFIC_QUERY_KEY, "operator", operator.name, start, end],
    queryFn: () =>
      getTraffic({ start, end, groupBy: "radio", operator: operator.name }),
    enabled: auth.can("traffic:read"),
    refetchInterval: TRAFFIC_REFRESH_MS,
  });

  const rows = new Map<string, RadioRow>(
    (operator.ue_connections_by_radio ?? []).map((r) => [
      r.ref,
      { ...r, downlink_bytes: 0, uplink_bytes: 0 },
    ]),
  );
  for (const t of traffic.data?.rows ?? []) {
    if (!t.radio) continue;
    const row = rows.get(t.radio.ref) ?? {
      ref: t.radio.ref,
      type: t.radio.ref.startsWith("gNB") ? "gNB" : "eNB",
      name: t.radio.name ?? t.radio.ref,
      ue_connections: 0,
      downlink_bytes: 0,
      uplink_bytes: 0,
    };
    rows.set(t.radio.ref, {
      ...row,
      downlink_bytes: t.downlink_bytes,
      uplink_bytes: t.uplink_bytes,
    });
  }
  return [...rows.values()];
}

function RadioConnections({ rows }: { rows: RadioRow[] }) {
  const columns: GridColDef<RadioRow>[] = [
    {
      field: "ref",
      headerName: "Radio",
      description:
        "A radio that broadcasts one of this operator's PLMNs, or that has devices connected to it.",
      flex: 1,
      minWidth: 160,
      renderCell: ({ row }) => {
        const label = radioLabel(row, row.ref);
        return (
          <OneLine title={label}>
            <Link
              component={RouterLink}
              to={radioPath(row.ref)}
              variant="body2"
              sx={linkSx}
            >
              {label}
            </Link>
          </OneLine>
        );
      },
    },
    {
      field: "ue_connections",
      headerName: "UE Connections",
      description:
        "Devices connected to this operator through the radio: one per active phone, over 4G (S1) or 5G (NG).",
      flex: 0.5,
      minWidth: 145,
      renderCell: ({ row }) => <OneLine title={String(row.ue_connections)} />,
    },
    trafficColumn("downlink_bytes", "Downlink (7 Days)"),
    trafficColumn("uplink_bytes", "Uplink (7 Days)"),
  ];
  return (
    <DataGrid<RadioRow>
      aria-labelledby="ue-connections-title"
      rows={rows}
      columns={columns}
      getRowId={(row) => row.ref}
      disableColumnSorting
      disableColumnFilter
      disableColumnMenu
      disableRowSelectionOnClick
      disableVirtualization
      hideFooter
      autoHeight
      localeText={{ noRowsLabel: "No radios." }}
      sx={gridSx}
    />
  );
}

function OperatorSections({
  operator,
  editable,
  onRenamed,
}: {
  operator: Operator;
  editable: boolean;
  onRenamed: (name: string) => void;
}) {
  const auth = useAuth();
  const [editing, setEditing] = useState<Editing | null>(null);
  const close = () => setEditing(null);
  const editButton = (next: Editing, section: string) =>
    editable && (
      <Button
        size="small"
        variant="outlined"
        aria-label={`Edit ${section}`}
        onClick={() => setEditing(next)}
      >
        Edit
      </Button>
    );

  const enb = operator.global_enb_id;
  const gnb = operator.global_gnb_id;
  const radioRows = useRadioRows(operator);
  const { mmes, amfs } = operator;
  const nodeOf = (kind: CoreNodeKind, key: string) =>
    kind === "MME"
      ? mmes.find((n) => coreNodeKey(n) === key)
      : amfs.find((n) => coreNodeKey(n) === key);
  const rowOf = (kind: CoreNodeKind, key: string) => {
    if (kind === "MME") {
      const mme = mmes.find((n) => coreNodeKey(n) === key);
      return mme && mmeRow(mme);
    }
    const amf = amfs.find((n) => coreNodeKey(n) === key);
    return amf && amfRow(amf);
  };
  const selected =
    editing?.type === "edit" || editing?.type === "delete"
      ? nodeOf(editing.kind, editing.key)
      : undefined;
  const viewing =
    editing?.type === "view" ? rowOf(editing.kind, editing.key) : undefined;
  const notSet = (
    <Box component="span" sx={{ color: "text.secondary" }}>
      Not set
    </Box>
  );
  const userPlane = operator.user_plane?.status;

  return (
    <>
      <SectionHeader
        id="overview-title"
        title="Overview"
        description="How Ella MOCN identifies this operator."
        first
      >
        {editButton({ type: "overview" }, "Overview")}
      </SectionHeader>
      <Panel>
        <SettingsTable
          label="Overview"
          compact
          columns={2}
          rows={[
            {
              label: "Name",
              help: "The name of this operator in Ella MOCN.",
              value: <OneLine title={operator.name} />,
            },
            {
              label: "PLMNs",
              help: "The network codes (PLMN IDs, MCC-MNC) of this operator. Phones that pick one of them are sent to this operator's core.",
              value: (
                <OneLine title={operator.plmns.map(formatPLMN).join(", ")} />
              ),
            },
            {
              label: ENB_IDENTITY_LABEL,
              help: ENB_IDENTITY_HELP,
              value: enb ? <OneLine title={formatGlobalENBID(enb)} /> : notSet,
            },
            {
              label: GNB_IDENTITY_LABEL,
              help: GNB_IDENTITY_HELP,
              value: gnb ? <OneLine title={formatGlobalGNBID(gnb)} /> : notSet,
            },
            {
              label: "PWS Operator",
              help: PWS_HELP,
              value: operator.pws_operator ? "Yes" : "No",
            },
          ]}
        />
      </Panel>
      <SectionHeader
        id="user-plane-title"
        title="User Plane"
        description="How this operator's user traffic reaches its gateways."
      >
        {editButton({ type: "userPlane" }, "User Plane")}
      </SectionHeader>
      <Panel>
        <SettingsTable
          label="User Plane"
          compact
          columns={2}
          rows={[
            {
              label: "Status",
              help: USER_PLANE_STATUS_HELP,
              wide: true,
              value: userPlane ? (
                <StateChip
                  state={userPlane.state}
                  hint={
                    <>
                      {userPlane.reason && (
                        <Box>
                          {USER_PLANE_REASONS[userPlane.reason] ??
                            userPlane.reason}
                        </Box>
                      )}
                      <Box>
                        Since{" "}
                        {formatDateTime(userPlane.since, { seconds: true })}
                      </Box>
                    </>
                  }
                />
              ) : (
                <StateChip
                  state="off"
                  hint={
                    (operator.user_plane?.aggregation ?? true)
                      ? "Ella MOCN runs without a user plane."
                      : undefined
                  }
                />
              ),
            },
            {
              label: "Interface",
              help: USER_PLANE_INTERFACE_HELP,
              value: userPlane?.interface ? (
                <OneLine title={userPlane.interface} />
              ) : (
                NONE
              ),
            },
            {
              label: "Addresses",
              help: USER_PLANE_ADDRESSES_HELP,
              value: userPlane?.addresses.length ? (
                <OneLine title={userPlane.addresses.join(", ")} />
              ) : (
                NONE
              ),
            },
          ]}
        />
      </Panel>
      <IPsecSection operator={operator} editable={editable} />

      <CoreNodes
        mmes={mmes}
        amfs={amfs}
        identity={{ MME: enb !== undefined, AMF: gnb !== undefined }}
        editable={editable}
        onAdd={() => setEditing({ type: "add" })}
        onView={({ kind, key }) => setEditing({ type: "view", kind, key })}
        onEdit={({ kind, key }) => setEditing({ type: "edit", kind, key })}
        onDelete={({ kind, key }) => setEditing({ type: "delete", kind, key })}
      />

      <SectionHeader
        id="ue-connections-title"
        title="Radios"
        description="The devices connected to this operator through each radio, and its traffic over the last 7 days."
      />
      <RadioConnections rows={radioRows} />

      {editing?.type === "overview" && (
        <EditOverviewDialog
          operator={operator}
          pwsEditable={auth.can("pws:update")}
          onClose={close}
          onRenamed={onRenamed}
        />
      )}
      {editing?.type === "userPlane" && (
        <EditUserPlaneDialog operator={operator} onClose={close} />
      )}
      {editing?.type === "add" && (
        <CoreNodeDialog operator={operator} onClose={close} />
      )}
      {viewing && <CoreNodeDetailsDialog node={viewing} onClose={close} />}
      {editing?.type === "edit" && selected && (
        <CoreNodeDialog
          operator={operator}
          kind={editing.kind}
          node={selected}
          onClose={close}
        />
      )}
      {editing?.type === "delete" && selected && (
        <DeleteDialog
          operator={operator}
          title={`Delete ${editing.kind}`}
          description={`Delete ${editing.kind} ${formatAddresses(selected)}? Ella MOCN closes its ${editing.kind === "MME" ? "S1" : "NG"} association, and the phones it serves lose their connection.`}
          change={
            editing.kind === "MME"
              ? { mmes: mmes.filter((n) => coreNodeKey(n) !== editing.key) }
              : { amfs: amfs.filter((n) => coreNodeKey(n) !== editing.key) }
          }
          message={`${editing.kind} deleted successfully.`}
          failure={`Failed to delete ${editing.kind}`}
          onClose={close}
        />
      )}
    </>
  );
}

export default function OperatorDetail() {
  const name = useParams<{ name: string }>().name ?? "";
  const auth = useAuth();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  const [deleting, setDeleting] = useState(false);

  const operator = useQuery({
    queryKey: operatorQueryKey(name),
    queryFn: () => getOperator(name),
    refetchInterval: OPERATOR_REFRESH_MS,
  });

  const remove = useMutation({
    mutationFn: () => deleteOperator(name),
    onSuccess: () => {
      queryClient.removeQueries({ queryKey: operatorQueryKey(name) });
      void queryClient.invalidateQueries({ queryKey: ["operators"] });
      showSnackbar("Operator deleted successfully.", "success");
      navigate("/operators", { replace: true });
    },
    onError: (error) => {
      setDeleting(false);
      showSnackbar(
        `Failed to delete operator: ${errorMessage(error)}`,
        "error",
      );
    },
  });

  const editable = auth.can("operator:update") && operator.data !== undefined;

  return (
    <Box component="section" aria-labelledby="operator-title">
      <PageHeader
        id="operator-title"
        title={name}
        parent={{ label: "Operators", to: "/operators" }}
        action={
          editable && (
            <Button
              variant="outlined"
              color="error"
              onClick={() => setDeleting(true)}
            >
              Delete
            </Button>
          )
        }
      />
      <QueryAlert query={operator} subject="this operator" />
      {operator.data ? (
        <OperatorSections
          operator={operator.data}
          editable={editable}
          onRenamed={(renamed) => {
            queryClient.removeQueries({ queryKey: operatorQueryKey(name) });
            navigate(operatorPath(renamed), { replace: true });
          }}
        />
      ) : (
        operator.isPending && <Skeleton variant="rounded" height={240} />
      )}
      {deleting && (
        <ConfirmDialog
          title="Delete Operator"
          description={`Delete ${name}? Ella MOCN disconnects from its MMEs and AMFs, and its phones lose service on the shared radios. This cannot be undone.`}
          confirmLabel="Delete"
          pending={remove.isPending}
          onConfirm={() => remove.mutate()}
          onClose={() => setDeleting(false)}
        />
      )}
    </Box>
  );
}
