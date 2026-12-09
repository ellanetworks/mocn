import { useState } from "react";
import { TextField } from "@mui/material";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import EditDialog from "@/components/EditDialog";
import { useSnackbar } from "@/contexts/SnackbarContext";
import {
  updateSignallingMessageSettings,
  type SignallingMessageSettings,
} from "@/queries/signalling_messages";

export const SETTINGS_QUERY_KEY = ["signalling-messages", "settings"];

const inRange = (value: string, min: number, max: number) =>
  /^\d+$/.test(value) && Number(value) >= min && Number(value) <= max;

export const formatBytes = (bytes: number): string => {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${unit === 0 ? value : value.toFixed(1)} ${units[unit]}`;
};

export default function SignallingMessageSettingsDialog({
  settings,
  onClose,
}: {
  settings: SignallingMessageSettings;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  const [days, setDays] = useState(String(settings.retention_days));
  const [size, setSize] = useState(String(settings.max_size_gb));
  const daysValid = inRange(days, 1, 365);
  const sizeValid = inRange(size, 1, 1000);

  const mutation = useMutation({
    mutationFn: updateSignallingMessageSettings,
    onSuccess: (updated) => {
      queryClient.setQueryData(SETTINGS_QUERY_KEY, updated);
      showSnackbar("Retention updated successfully.", "success");
      onClose();
    },
  });

  return (
    <EditDialog
      title="Signalling Message Retention"
      submitLabel="Save"
      pendingLabel="Saving…"
      failure="Could not update the retention"
      description={`Each Ella MOCN node stores its own messages. This node stores ${formatBytes(settings.stored_bytes)}.`}
      valid={daysValid && sizeValid}
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() =>
        mutation.mutate({
          enabled: settings.enabled,
          retention_days: Number(days),
          max_size_gb: Number(size),
        })
      }
      onClose={onClose}
    >
      <TextField
        label="Retention (days)"
        value={days}
        onChange={(e) => setDays(e.target.value)}
        error={!daysValid}
        helperText="Messages older than this are deleted. From 1 to 365."
        slotProps={{ htmlInput: { inputMode: "numeric" } }}
        required
      />
      <TextField
        label="Maximum size per node (GiB)"
        value={size}
        onChange={(e) => setSize(e.target.value)}
        error={!sizeValid}
        helperText="Above this size, the oldest messages are deleted. From 1 to 1000."
        slotProps={{ htmlInput: { inputMode: "numeric" } }}
        required
      />
    </EditDialog>
  );
}
