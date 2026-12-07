import { useState } from "react";
import {
  Box,
  Button,
  Chip,
  Link,
  Skeleton,
  useMediaQuery,
} from "@mui/material";
import { useTheme } from "@mui/material/styles";
import { DataGrid, type GridColDef } from "@mui/x-data-grid";
import { useQuery } from "@tanstack/react-query";
import { Link as RouterLink, useNavigate } from "react-router-dom";
import { CreateOperatorDialog } from "@/components/OperatorDialogs";
import OneLine from "@/components/OneLine";
import PageHeader from "@/components/PageHeader";
import QueryAlert from "@/components/QueryAlert";
import { useAuth } from "@/contexts/AuthContext";
import { listOperators, type Operator } from "@/queries/operators";
import StateChip from "@/components/StateChip";
import { IPSEC_REASONS } from "@/utils/ipsec";
import { GRID_SX } from "@/utils/layout";
import {
  coreNodesUp,
  formatPLMN,
  operatorPath,
  PWS_HELP,
} from "@/utils/operators";

export const OPERATORS_REFRESH_MS = 5000;

const NONE = "—";

const gridSx = {
  ...GRID_SX,
  "& .MuiDataGrid-cell": {
    ...GRID_SX["& .MuiDataGrid-cell"],
    display: "flex",
    alignItems: "center",
  },
};

function CoreNodesChip({ operator }: { operator: Operator }) {
  const { up, total } = coreNodesUp(operator);
  if (total === 0) {
    return <Chip label="None" size="small" variant="outlined" />;
  }
  return (
    <Chip
      label={`${up}/${total} up`}
      size="small"
      color={up === total ? "success" : up > 0 ? "warning" : "default"}
    />
  );
}

const columns: GridColDef<Operator>[] = [
  {
    field: "name",
    headerName: "Name",
    flex: 1,
    minWidth: 100,
    renderCell: ({ row }) => (
      <OneLine title={row.name}>
        <Link
          component={RouterLink}
          to={operatorPath(row.name)}
          variant="body2"
          sx={{ color: "link", textDecoration: "underline" }}
        >
          {row.name}
        </Link>
      </OneLine>
    ),
  },
  {
    field: "plmns",
    headerName: "PLMNs",
    description: "The network codes (PLMN IDs, MCC-MNC) of the operator.",
    flex: 1,
    minWidth: 140,
    renderCell: ({ row }) => (
      <OneLine title={row.plmns.map(formatPLMN).join(", ")} />
    ),
  },
  {
    field: "ue_connections",
    headerName: "UE Connections",
    description:
      "Devices connected to the operator's core: one per active phone, over 4G (S1) or 5G (NG).",
    flex: 0.5,
    minWidth: 145,
    renderCell: ({ row }) => (
      <OneLine title={String(row.ue_connections ?? NONE)} />
    ),
  },
  {
    field: "pws_operator",
    headerName: "PWS",
    description: PWS_HELP,
    width: 90,
    renderCell: ({ row }) => (row.pws_operator ? "Yes" : "No"),
  },
  {
    field: "ipsec",
    headerName: "IPsec",
    description:
      "Up: the tunnel to the operator's security gateway carries its traffic. Connecting, Down: not yet, or failed. Off: IPsec is not used.",
    width: 130,
    renderCell: ({ row }) =>
      row.ipsec?.status ? (
        <StateChip
          state={row.ipsec.status.state}
          hint={
            row.ipsec.status.reason
              ? IPSEC_REASONS[row.ipsec.status.reason]
              : undefined
          }
        />
      ) : row.ipsec ? (
        NONE
      ) : (
        <StateChip state="off" />
      ),
  },
  {
    field: "core_nodes",
    headerName: "Core Network Nodes",
    description:
      "How many of the operator's MMEs and AMFs are up, out of all of them.",
    flex: 0.6,
    minWidth: 120,
    renderCell: ({ row }) => <CoreNodesChip operator={row} />,
  },
];

const HIDDEN_ON_PHONE = {
  plmns: false,
  ue_connections: false,
  pws_operator: false,
};

export default function Operators() {
  const auth = useAuth();
  const navigate = useNavigate();
  const theme = useTheme();
  const phone = useMediaQuery(theme.breakpoints.down("sm"));
  const [creating, setCreating] = useState(false);
  const editable = auth.can("operator:update");

  const operators = useQuery({
    queryKey: ["operators"],
    queryFn: listOperators,
    refetchInterval: OPERATORS_REFRESH_MS,
  });

  return (
    <Box component="section" aria-labelledby="operators-title">
      <PageHeader
        id="operators-title"
        title="Operators"
        count={operators.data?.length}
        description="The operators that share the radio network, each with its PLMNs and its core network."
        action={
          editable && (
            <Button
              variant="contained"
              color="success"
              onClick={() => setCreating(true)}
            >
              Create
            </Button>
          )
        }
      />
      <QueryAlert query={operators} subject="operators" />
      {operators.isPending && <Skeleton variant="rounded" height={120} />}
      {operators.data && (
        <DataGrid<Operator>
          aria-label="Operators"
          rows={operators.data}
          columns={columns}
          columnVisibilityModel={phone ? HIDDEN_ON_PHONE : {}}
          getRowId={(row) => row.name}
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
      )}
      {creating && (
        <CreateOperatorDialog
          onClose={() => setCreating(false)}
          onCreated={(name) => navigate(operatorPath(name))}
        />
      )}
    </Box>
  );
}
