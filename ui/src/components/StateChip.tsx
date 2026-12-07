import type { ReactNode } from "react";
import { Chip, Tooltip, type ChipProps } from "@mui/material";
import type {
  AMFState,
  IPsecState,
  MMEState,
  UserPlaneState,
} from "@/queries/operators";
import type { RadioState } from "@/queries/radios";
import type { CertificateStatus } from "@/utils/certificates";

type State =
  | MMEState
  | AMFState
  | RadioState
  | UserPlaneState
  | IPsecState
  | CertificateStatus
  | "missing"
  | "none"
  | "csr_pending";

const STATE_LABELS: Record<State, string> = {
  disconnected: "Disconnected",
  connected: "Connected",
  up: "Up",
  setup_failed: "Setup failed",
  ready: "Ready",
  unavailable: "Unavailable",
  off: "Off",
  connecting: "Connecting",
  down: "Down",
  csr_pending: "CSR pending",
  missing: "Missing",
  none: "None",
  expired: "Expired",
  expiring: "Expiring",
  warnings: "Warnings",
  valid: "Valid",
};

const STATE_COLORS: Record<State, ChipProps["color"]> = {
  disconnected: "default",
  connected: "warning",
  up: "success",
  setup_failed: "default",
  ready: "success",
  unavailable: "error",
  off: "default",
  connecting: "warning",
  down: "error",
  csr_pending: "warning",
  missing: "error",
  none: "default",
  expired: "error",
  expiring: "warning",
  warnings: "warning",
  valid: "success",
};

export default function StateChip({
  state,
  hint,
}: {
  state: State;
  hint?: ReactNode;
}) {
  const chip = (
    <Chip
      label={STATE_LABELS[state] ?? state}
      color={STATE_COLORS[state] ?? "default"}
      size="small"
    />
  );

  return hint ? (
    <Tooltip title={hint} arrow describeChild>
      {chip}
    </Tooltip>
  ) : (
    chip
  );
}
