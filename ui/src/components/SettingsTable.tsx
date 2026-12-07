import type { ReactNode } from "react";
import {
  Box,
  IconButton,
  Skeleton,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableRow,
  Tooltip,
} from "@mui/material";
import EditIcon from "@mui/icons-material/Edit";
import CopyButton from "@/components/CopyButton";
import { TABLE_CONTAINER_SX } from "@/utils/layout";

export interface Copy {
  value: string;
  label: string;
}

export const LINE_SX = {
  minHeight: 30,
  display: "flex",
  alignItems: "center",
  gap: 1,
};

export interface SettingRow {
  label: string;
  help: string;
  value: ReactNode;
  dense?: boolean;
  wide?: boolean;
  onEdit?: () => void;
  copy?: Copy | Copy[];
}

const COMPACT_ROW_SX = {
  display: "flex",
  alignItems: "center",
  minHeight: 44,
  borderBottom: 1,
  borderColor: "divider",
  "& > td": { border: 0, py: 0.5 },
} as const;

function CompactSettingsTable({
  rows,
  label,
  columns,
}: {
  rows: SettingRow[];
  label: string;
  columns: 1 | 2;
}) {
  return (
    <Table aria-label={label} sx={{ mb: "-1px" }}>
      <TableBody
        sx={{
          display: "grid",
          gridTemplateColumns:
            columns === 2
              ? { xs: "minmax(0, 1fr)", md: "repeat(2, minmax(0, 1fr))" }
              : "minmax(0, 1fr)",
        }}
      >
        {rows.map((row) => (
          <TableRow
            key={row.label}
            sx={{
              ...COMPACT_ROW_SX,
              ...(row.wide && { gridColumn: "1 / -1" }),
            }}
          >
            <TableCell
              sx={{
                flex:
                  row.wide && columns === 2
                    ? { xs: "0 0 38%", md: "0 0 19%" }
                    : "0 0 38%",
                minWidth: 0,
                color: "text.secondary",
              }}
            >
              <Tooltip title={row.help} arrow describeChild>
                <Box component="span">{row.label}</Box>
              </Tooltip>
            </TableCell>
            <TableCell
              sx={{ flex: 1, minWidth: 0, overflowWrap: "anywhere", px: 0 }}
            >
              {row.value}
            </TableCell>
            <TableCell sx={{ flex: "0 0 auto", px: 1 }}>
              <Stack direction="row" sx={{ gap: 0.5 }}>
                {[row.copy ?? []].flat().map((c) => (
                  <CopyButton key={c.value} value={c.value} label={c.label} />
                ))}
                {row.onEdit && (
                  <IconButton
                    size="small"
                    onClick={row.onEdit}
                    aria-label={`Edit ${row.label}`}
                  >
                    <EditIcon fontSize="small" color="primary" />
                  </IconButton>
                )}
              </Stack>
            </TableCell>
          </TableRow>
        ))}
        {columns === 2 && rows.filter((r) => !r.wide).length % 2 === 1 && (
          <TableRow
            aria-hidden
            sx={{ ...COMPACT_ROW_SX, display: { xs: "none", md: "flex" } }}
          />
        )}
      </TableBody>
    </Table>
  );
}

export default function SettingsTable({
  rows,
  label,
  loading = false,
  compact,
  columns = 1,
}: {
  rows: SettingRow[];
  label: string;
  loading?: boolean;
  compact?: boolean;
  columns?: 1 | 2;
}) {
  if (compact)
    return <CompactSettingsTable rows={rows} label={label} columns={columns} />;

  return (
    <TableContainer sx={TABLE_CONTAINER_SX}>
      <Table aria-label={label}>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={row.label} sx={{ height: 63 }}>
              <TableCell sx={{ fontWeight: 600, width: "35%", maxWidth: 0 }}>
                <Tooltip title={row.help} arrow describeChild>
                  <Box component="span">{row.label}</Box>
                </Tooltip>
              </TableCell>
              <TableCell
                sx={{
                  width: "55%",
                  maxWidth: 0,
                  overflowWrap: "anywhere",
                  ...(row.dense && { py: 0 }),
                }}
              >
                {loading ? <Skeleton variant="text" width={160} /> : row.value}
              </TableCell>
              <TableCell sx={{ width: "10%" }}>
                <Stack
                  direction="row"
                  sx={{ justifyContent: "flex-end", gap: 0.5 }}
                >
                  {row.copy && !loading && (
                    <Stack sx={{ gap: 0.5 }}>
                      {[row.copy].flat().map((c) => (
                        <Box key={c.value} sx={LINE_SX}>
                          <CopyButton value={c.value} label={c.label} />
                        </Box>
                      ))}
                    </Stack>
                  )}
                  {row.onEdit && (
                    <IconButton
                      size="small"
                      onClick={row.onEdit}
                      disabled={loading}
                      aria-label={`Edit ${row.label}`}
                    >
                      <EditIcon fontSize="small" color="primary" />
                    </IconButton>
                  )}
                </Stack>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </TableContainer>
  );
}
