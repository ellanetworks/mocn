import { Box, Link, Skeleton } from "@mui/material";
import { DataGrid, type GridColDef } from "@mui/x-data-grid";
import { useQuery } from "@tanstack/react-query";
import { Link as RouterLink, useParams } from "react-router-dom";
import { AllowRadioButton } from "@/components/AllowlistDialogs";
import OneLine from "@/components/OneLine";
import PageHeader from "@/components/PageHeader";
import Panel from "@/components/Panel";
import QueryAlert from "@/components/QueryAlert";
import SectionHeader from "@/components/SectionHeader";
import RadioOverview from "@/components/RadioOverview";
import {
  getRadio,
  radioLabel,
  type OperatorUEConnections,
  type Radio,
} from "@/queries/radios";
import { useAuth } from "@/contexts/AuthContext";
import {
  getTraffic,
  TRAFFIC_QUERY_KEY,
  TRAFFIC_REFRESH_MS,
} from "@/queries/traffic";
import { GRID_SX } from "@/utils/layout";
import { formatTraffic, lastSevenDays } from "@/utils/traffic";
import { operatorPath } from "@/utils/operators";

export const RADIO_REFRESH_MS = 5000;

const gridSx = {
  ...GRID_SX,
  "& .MuiDataGrid-cell": {
    ...GRID_SX["& .MuiDataGrid-cell"],
    display: "flex",
    alignItems: "center",
  },
};

type OperatorRow = OperatorUEConnections & {
  key: string;
  deleted: boolean;
  downlink_bytes: number;
  uplink_bytes: number;
};

const trafficColumn = (
  field: "downlink_bytes" | "uplink_bytes",
  headerName: string,
): GridColDef<OperatorRow> => ({
  field,
  headerName,
  description: "Traffic over the last 7 days.",
  flex: 0.5,
  minWidth: 150,
  renderCell: ({ row }) => <OneLine title={formatTraffic(row[field])} />,
});

const OPERATOR_COLUMNS: GridColDef<OperatorRow>[] = [
  {
    field: "operator",
    headerName: "Operator",
    description:
      "An operator whose network the radio broadcasts, or that has devices connected through it.",
    flex: 1,
    minWidth: 160,
    renderCell: ({ row }) =>
      row.deleted ? (
        <OneLine title={`${row.operator} (deleted)`} />
      ) : (
        <OneLine title={row.operator}>
          <Link
            component={RouterLink}
            to={operatorPath(row.operator)}
            variant="body2"
            sx={{ color: "link", textDecoration: "underline" }}
          >
            {row.operator}
          </Link>
        </OneLine>
      ),
  },
  {
    field: "ue_connections",
    headerName: "UE Connections",
    description:
      "Devices connected to the operator through this radio: one per active phone, over 4G (S1) or 5G (NG).",
    flex: 0.5,
    minWidth: 145,
    renderCell: ({ row }) => <OneLine title={String(row.ue_connections)} />,
  },
  trafficColumn("downlink_bytes", "Downlink (7 Days)"),
  trafficColumn("uplink_bytes", "Uplink (7 Days)"),
];

function useOperatorRows(radio: Radio): OperatorRow[] {
  const auth = useAuth();
  const ref = radio.ref ?? "";
  const { start, end } = lastSevenDays();
  const traffic = useQuery({
    queryKey: [...TRAFFIC_QUERY_KEY, "radio", ref, start, end],
    queryFn: () => getTraffic({ start, end, groupBy: "operator", radio: ref }),
    enabled: auth.can("traffic:read") && ref !== "",
    refetchInterval: TRAFFIC_REFRESH_MS,
  });

  const rows = new Map<string, OperatorRow>(
    (radio.ue_connections_by_operator ?? []).map((o) => [
      o.operator,
      {
        ...o,
        key: o.operator,
        deleted: false,
        downlink_bytes: 0,
        uplink_bytes: 0,
      },
    ]),
  );
  for (const t of traffic.data?.rows ?? []) {
    if (!t.operator) continue;
    const key = t.operator.deleted ? `#${t.operator.id}` : t.operator.name;
    const row = rows.get(key) ?? {
      key,
      operator: t.operator.name || `Operator ${t.operator.id}`,
      deleted: t.operator.deleted,
      ue_connections: 0,
      downlink_bytes: 0,
      uplink_bytes: 0,
    };
    rows.set(key, {
      ...row,
      downlink_bytes: t.downlink_bytes,
      uplink_bytes: t.uplink_bytes,
    });
  }
  return [...rows.values()];
}

const radioTitle = (radio: Radio) =>
  radioLabel(radio, radio.ref ?? radio.tnl_addresses.join(", "));

function RadioSections({ radio }: { radio: Radio }) {
  const rows = useOperatorRows(radio);
  return (
    <>
      <SectionHeader
        id="overview-title"
        title="Overview"
        description="What this radio is and whether it is up."
        first
      />
      <Panel>
        <RadioOverview radio={radio} compact />
      </Panel>

      <SectionHeader
        id="ue-connections-title"
        title="Operators"
        description="The devices connected through this radio, and its traffic over the last 7 days, for each operator."
      />
      <DataGrid<OperatorRow>
        aria-labelledby="ue-connections-title"
        rows={rows}
        columns={OPERATOR_COLUMNS}
        getRowId={(row) => row.key}
        disableColumnSorting
        disableColumnFilter
        disableColumnMenu
        disableRowSelectionOnClick
        disableVirtualization
        hideFooter
        autoHeight
        localeText={{ noRowsLabel: "No operators." }}
        sx={gridSx}
      />
    </>
  );
}

export default function RadioDetail() {
  const ref = useParams<{ ref: string }>().ref ?? "";
  const radio = useQuery({
    queryKey: ["radios", "radio", ref],
    queryFn: () => getRadio(ref),
    refetchInterval: RADIO_REFRESH_MS,
  });

  return (
    <Box component="section" aria-labelledby="radio-title">
      <PageHeader
        id="radio-title"
        title={radio.data ? radioTitle(radio.data) : ref}
        parent={{ label: "Radios", to: "/radios" }}
        action={radio.data && <AllowRadioButton radio={radio.data} />}
      />
      <QueryAlert query={radio} subject="this radio" />
      {radio.data ? (
        <RadioSections radio={radio.data} />
      ) : (
        radio.isPending && <Skeleton variant="rounded" height={240} />
      )}
    </Box>
  );
}
