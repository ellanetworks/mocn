import { useState } from "react";
import {
  Box,
  Button,
  IconButton,
  Skeleton,
  Tooltip,
  useMediaQuery,
} from "@mui/material";
import { useTheme } from "@mui/material/styles";
import DeleteIcon from "@mui/icons-material/Delete";
import EditIcon from "@mui/icons-material/Edit";
import {
  DataGrid,
  type GridColDef,
  type GridPaginationModel,
} from "@mui/x-data-grid";
import { useQuery } from "@tanstack/react-query";
import {
  AllowlistEntryDialog,
  RemoveAllowlistEntryDialog,
} from "@/components/AllowlistDialogs";
import OneLine from "@/components/OneLine";
import SectionHeader from "@/components/SectionHeader";
import QueryAlert from "@/components/QueryAlert";
import { useAuth } from "@/contexts/AuthContext";
import { listAllowlist, type AllowlistEntry } from "@/queries/radio_allowlist";
import { GRID_SX } from "@/utils/layout";
import { formatPLMN } from "@/utils/operators";
import { formatEntryID } from "@/utils/radioAllowlist";
import { RADIO_TYPE_HELP, RADIO_TYPES } from "@/utils/radios";

export const ALLOWLIST_REFRESH_MS = 5000;

const gridSx = {
  ...GRID_SX,
  "& .MuiDataGrid-cell": {
    ...GRID_SX["& .MuiDataGrid-cell"],
    display: "flex",
    alignItems: "center",
  },
};

const columns = (
  actions:
    | {
        onEdit: (entry: AllowlistEntry) => void;
        onRemove: (entry: AllowlistEntry) => void;
      }
    | undefined,
): GridColDef<AllowlistEntry>[] => [
  {
    field: "global_id",
    headerName: "Radio",
    description:
      "The identity the radio must send when it connects (Global eNB ID or Global gNB ID), or Any radio.",
    flex: 1,
    minWidth: 200,
    renderCell: ({ row }) => <OneLine title={formatEntryID(row)} />,
  },
  {
    field: "type",
    headerName: "Type",
    description: RADIO_TYPE_HELP,
    flex: 0.3,
    minWidth: 100,
    renderCell: ({ row }) => (
      <OneLine title={row.type ? RADIO_TYPES[row.type] : "Any"} />
    ),
  },
  {
    field: "addresses",
    headerName: "Addresses",
    description:
      "The addresses or prefixes the radio can connect from. Any: every address.",
    flex: 0.7,
    minWidth: 140,
    renderCell: ({ row }) => (
      <OneLine
        title={row.addresses.length ? row.addresses.join(", ") : "Any"}
      />
    ),
  },
  {
    field: "plmns",
    headerName: "PLMNs",
    description: "The PLMNs the radio can broadcast.",
    flex: 0.6,
    minWidth: 120,
    renderCell: ({ row }) => (
      <OneLine
        title={row.plmns.length ? row.plmns.map(formatPLMN).join(", ") : "Any"}
      />
    ),
  },
  {
    field: "tacs",
    headerName: "TACs",
    description: "The tracking areas the radio can serve.",
    flex: 0.6,
    minWidth: 120,
    renderCell: ({ row }) => (
      <OneLine title={row.tacs.length ? row.tacs.join(", ") : "Any"} />
    ),
  },
  ...(actions
    ? [
        {
          field: "actions",
          headerName: "Actions",
          width: 100,
          align: "right",
          headerAlign: "right",
          renderCell: ({ row }) => (
            <>
              <Tooltip title="Edit" arrow>
                <IconButton
                  size="small"
                  aria-label={`Edit ${formatEntryID(row)}`}
                  onClick={() => actions.onEdit(row)}
                >
                  <EditIcon fontSize="small" color="primary" />
                </IconButton>
              </Tooltip>
              <Tooltip title="Remove" arrow>
                <IconButton
                  size="small"
                  aria-label={`Remove ${formatEntryID(row)}`}
                  onClick={() => actions.onRemove(row)}
                >
                  <DeleteIcon fontSize="small" color="primary" />
                </IconButton>
              </Tooltip>
            </>
          ),
        } satisfies GridColDef<AllowlistEntry>,
      ]
    : []),
];

const HIDDEN_ON_PHONE = {
  type: false,
  plmns: false,
  tacs: false,
};

export default function AllowlistSection() {
  const auth = useAuth();
  const theme = useTheme();
  const phone = useMediaQuery(theme.breakpoints.down("sm"));
  const editable = auth.can("radio:update");
  const [pagination, setPagination] = useState<GridPaginationModel>({
    page: 0,
    pageSize: 25,
  });
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<AllowlistEntry>();
  const [removing, setRemoving] = useState<AllowlistEntry>();
  const entries = useQuery({
    queryKey: ["radio-allowlist", pagination],
    queryFn: () =>
      listAllowlist({
        page: pagination.page + 1,
        perPage: pagination.pageSize,
      }),
    placeholderData: (prev) => prev,
    refetchInterval: ALLOWLIST_REFRESH_MS,
  });

  return (
    <Box component="section" aria-labelledby="radio-allowlist-title">
      <SectionHeader
        id="radio-allowlist-title"
        title="Allowlist"
        description="A radio can connect if at least one entry matches it: its identity, addresses, PLMNs and TACs. Other radios are refused."
      >
        {editable && (
          <Button
            variant="contained"
            color="success"
            onClick={() => setAdding(true)}
          >
            Add entry
          </Button>
        )}
      </SectionHeader>
      <QueryAlert query={entries} subject="radio allowlist" />
      {entries.isPending && <Skeleton variant="rounded" height={120} />}
      {entries.data && (
        <DataGrid<AllowlistEntry>
          aria-label="Radio Allowlist"
          rows={entries.data.items}
          getRowId={(row) => row.ref}
          columns={columns(
            editable
              ? { onEdit: setEditing, onRemove: setRemoving }
              : undefined,
          )}
          columnVisibilityModel={phone ? HIDDEN_ON_PHONE : {}}
          paginationMode="server"
          rowCount={entries.data.total_count}
          paginationModel={pagination}
          onPaginationModelChange={setPagination}
          pageSizeOptions={[25, 50]}
          disableColumnSorting
          disableColumnFilter
          disableColumnMenu
          disableRowSelectionOnClick
          disableVirtualization
          autoHeight
          localeText={{ noRowsLabel: "No radios on the allowlist." }}
          sx={gridSx}
        />
      )}
      {adding && <AllowlistEntryDialog onClose={() => setAdding(false)} />}
      {editing && (
        <AllowlistEntryDialog
          entry={editing}
          onClose={() => setEditing(undefined)}
        />
      )}
      {removing && (
        <RemoveAllowlistEntryDialog
          entry={removing}
          onClose={() => setRemoving(undefined)}
        />
      )}
    </Box>
  );
}
