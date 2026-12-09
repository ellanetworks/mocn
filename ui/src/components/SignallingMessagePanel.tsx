import {
  useCallback,
  useEffect,
  useState,
  type MouseEvent,
  type ReactNode,
} from "react";
import {
  Box,
  Divider,
  IconButton,
  Skeleton,
  Stack,
  Tab,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  Tabs,
  Typography,
} from "@mui/material";
import CloseIcon from "@mui/icons-material/Close";
import DragIndicatorIcon from "@mui/icons-material/DragIndicator";
import { useQuery } from "@tanstack/react-query";
import CopyButton from "@/components/CopyButton";
import { DecodedMessageView } from "@/components/DecodedMessage";
import Peers from "@/components/Peers";
import ProtocolChip from "@/components/ProtocolChip";
import QueryAlert from "@/components/QueryAlert";
import {
  getSignallingMessage,
  type SignallingMessageLeg,
} from "@/queries/signalling_messages";
import { formatPreciseTimestamp } from "@/utils/dates";
import {
  legGroups,
  operatorsOf,
  peerOf,
  radiosOf,
  type LegGroup,
} from "@/utils/signallingMessages";

const DEFAULT_WIDTH = 825;
const MIN_WIDTH = 350;
const MAX_VW = 0.8;
const TOOLBAR_HEIGHT = 64;

export const hexDump = (base64: string): string => {
  let bin: string;
  try {
    bin = atob(base64);
  } catch {
    return "";
  }

  const lines: string[] = [];
  for (let off = 0; off < bin.length; off += 16) {
    const hex: string[] = [];
    let ascii = "";
    for (let i = off; i < off + 16; i++) {
      if (i === off + 8) hex.push("");
      if (i < bin.length) {
        const c = bin.charCodeAt(i);
        hex.push(c.toString(16).padStart(2, "0"));
        ascii += c >= 0x20 && c <= 0x7e ? bin[i] : ".";
      } else {
        hex.push("  ");
      }
    }
    lines.push(
      `${off.toString(16).padStart(4, "0")}  ${hex.join(" ")}  ${ascii}`,
    );
  }
  return lines.join("\n");
};

function Meta({ label, value }: { label: string; value: ReactNode }) {
  return (
    <Box
      sx={{
        display: "grid",
        gridTemplateColumns: "180px 1fr",
        gap: 1,
        alignItems: "baseline",
      }}
    >
      <Typography variant="caption" sx={{ color: "text.secondary" }}>
        {label}
      </Typography>
      <Typography
        variant="subtitle2"
        component="div"
        sx={{ overflowWrap: "anywhere", minWidth: 0 }}
      >
        {value}
      </Typography>
    </Box>
  );
}

function Destinations({ legs }: { legs: SignallingMessageLeg[] }) {
  const sorted = [...legs].sort((a, b) =>
    peerOf(a).label.localeCompare(peerOf(b).label, undefined, {
      numeric: true,
    }),
  );
  return (
    <Box sx={{ maxHeight: 240, overflow: "auto" }}>
      <Table size="small" stickyHeader>
        <TableHead>
          <TableRow>
            <TableCell>
              {legs[0].side === "radio" ? "Radio" : "Operator"}
            </TableCell>
            <TableCell>Remote Address</TableCell>
            <TableCell>Timestamp</TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {sorted.map((leg) => (
            <TableRow key={leg.id}>
              <TableCell>
                <Peers peers={[peerOf(leg)]} />
              </TableCell>
              <TableCell>{leg.remote_address || "—"}</TableCell>
              <TableCell>{formatPreciseTimestamp(leg.timestamp)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Box>
  );
}

function LegDetails({ group }: { group: LegGroup }) {
  const leg = group.legs[0];
  const dump = leg.raw ? hexDump(leg.raw) : "";

  return (
    <Stack spacing={1.5}>
      {group.legs.length > 1 ? (
        <Destinations legs={group.legs} />
      ) : (
        <Stack spacing={1.25}>
          <Meta
            label="Timestamp"
            value={formatPreciseTimestamp(leg.timestamp)}
          />
          <Meta label="Local Address" value={leg.local_address || "—"} />
          <Meta label="Remote Address" value={leg.remote_address || "—"} />
        </Stack>
      )}
      <Divider />
      <Box>
        <Stack
          direction="row"
          sx={{ alignItems: "center", justifyContent: "space-between" }}
        >
          <Typography variant="subtitle2">Decoded</Typography>
          {leg.decoded && (
            <CopyButton
              value={JSON.stringify(leg.decoded, null, 2)}
              label="decoded message"
            />
          )}
        </Stack>
        {leg.decoded ? (
          <DecodedMessageView decoded={leg.decoded} />
        ) : (
          <Typography variant="body2">No decoded content.</Typography>
        )}
      </Box>
      <Divider />
      <Box>
        <Stack
          direction="row"
          sx={{ alignItems: "center", justifyContent: "space-between" }}
        >
          <Typography variant="subtitle2">Raw</Typography>
          {dump && <CopyButton value={dump} label="raw message" />}
        </Stack>
        <Box
          component="pre"
          sx={{
            m: 0,
            fontSize: 12,
            lineHeight: 1.4,
            color: "text.secondary",
            overflow: "auto",
          }}
        >
          {dump || "—"}
        </Box>
      </Box>
    </Stack>
  );
}

function MessageTabs({ id }: { id: number }) {
  const [tab, setTab] = useState(0);
  const message = useQuery({
    queryKey: ["signalling-messages", "message", id],
    queryFn: () => getSignallingMessage(id),
    staleTime: Infinity,
  });
  const groups = message.data
    ? legGroups([message.data, ...message.data.legs])
    : [];
  const current = Math.min(tab, groups.length - 1);

  return (
    <>
      <QueryAlert query={message} subject="this signalling message" />
      {message.isPending && <Skeleton variant="rounded" height={240} />}
      {message.data && (
        <>
          <Stack spacing={1.25} sx={{ mb: 1.5 }}>
            <Meta
              label="Radio"
              value={<Peers peers={radiosOf(message.data)} noun="radios" />}
            />
            <Meta
              label="Operator"
              value={<Peers peers={operatorsOf(message.data)} />}
            />
          </Stack>
          <Tabs
            value={current}
            onChange={(_, value: number) => setTab(value)}
            variant="scrollable"
            scrollButtons={false}
            sx={{ mb: 1.5, borderBottom: 1, borderColor: "divider" }}
          >
            {groups.map((g) => (
              <Tab
                key={g.legs[0].id}
                label={g.title}
                sx={{ textTransform: "none" }}
              />
            ))}
          </Tabs>
          <LegDetails group={groups[current]} />
        </>
      )}
    </>
  );
}

export default function SignallingMessagePanel({
  open,
  id,
  title,
  protocol,
  onClose,
}: {
  open: boolean;
  id?: number;
  title?: string;
  protocol?: string;
  onClose: () => void;
}) {
  const [width, setWidth] = useState(DEFAULT_WIDTH);
  const [dragging, setDragging] = useState(false);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  const startResize = useCallback((e: MouseEvent) => {
    e.preventDefault();
    setDragging(true);
    const move = (ev: globalThis.MouseEvent) => {
      const max = window.innerWidth * MAX_VW;
      setWidth(
        Math.max(MIN_WIDTH, Math.min(max, window.innerWidth - ev.clientX)),
      );
    };
    const up = () => {
      setDragging(false);
      document.removeEventListener("mousemove", move);
      document.removeEventListener("mouseup", up);
    };
    document.addEventListener("mousemove", move);
    document.addEventListener("mouseup", up);
  }, []);

  return (
    <Box
      component="aside"
      aria-label={title ?? "Signalling message"}
      aria-hidden={!open}
      data-open={open}
      sx={{
        position: "fixed",
        top: TOOLBAR_HEIGHT,
        right: 0,
        bottom: 0,
        width: { xs: "100%", md: width },
        transform: open ? "translateX(0)" : "translateX(100%)",
        visibility: open ? "visible" : "hidden",
        transition: dragging
          ? "none"
          : "transform 200ms ease-in-out, visibility 200ms",
        zIndex: (t) => t.zIndex.appBar - 1,
        bgcolor: "background.paper",
        boxShadow: open ? 8 : "none",
        display: "flex",
      }}
    >
      <Box
        onMouseDown={startResize}
        sx={{
          width: 12,
          flexShrink: 0,
          cursor: "ew-resize",
          display: { xs: "none", md: "flex" },
          alignItems: "center",
          justifyContent: "center",
          "&:hover .resize": { opacity: 1 },
        }}
      >
        <DragIndicatorIcon
          className="resize"
          sx={{ fontSize: 20, opacity: 0.5, color: "text.secondary" }}
        />
      </Box>
      <Box
        sx={{
          flex: 1,
          minWidth: 0,
          display: "flex",
          flexDirection: "column",
          borderLeft: 1,
          borderColor: "divider",
        }}
      >
        <Box
          sx={{
            px: 2,
            py: 1.5,
            borderBottom: 1,
            borderColor: "divider",
            display: "flex",
            alignItems: "center",
            gap: 1,
          }}
        >
          <Typography variant="h6" component="h2" noWrap sx={{ minWidth: 0 }}>
            {title ?? "Signalling message"}
          </Typography>
          {protocol && <ProtocolChip protocol={protocol} />}
          <Box sx={{ flex: 1 }} />
          <IconButton aria-label="Close" size="small" onClick={onClose}>
            <CloseIcon />
          </IconButton>
        </Box>
        <Box sx={{ flex: 1, minHeight: 0, overflow: "auto", px: 2, py: 1.5 }}>
          {open && id !== undefined && <MessageTabs key={id} id={id} />}
        </Box>
      </Box>
    </Box>
  );
}
