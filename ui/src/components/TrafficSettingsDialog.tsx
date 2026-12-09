import { useState } from "react";
import { TextField } from "@mui/material";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import EditDialog from "@/components/EditDialog";
import { useSnackbar } from "@/contexts/SnackbarContext";
import {
  TRAFFIC_QUERY_KEY,
  TRAFFIC_SETTINGS_QUERY_KEY,
  updateTrafficSettings,
  type TrafficSettings,
} from "@/queries/traffic";

const validDays = (value: string) =>
  /^\d+$/.test(value) && Number(value) >= 1 && Number(value) <= 365;

export default function TrafficSettingsDialog({
  settings,
  onClose,
}: {
  settings: TrafficSettings;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  const [days, setDays] = useState(String(settings.retention_days));

  const mutation = useMutation({
    mutationFn: updateTrafficSettings,
    onSuccess: (updated) => {
      queryClient.setQueryData(TRAFFIC_SETTINGS_QUERY_KEY, updated);
      void queryClient.invalidateQueries({ queryKey: TRAFFIC_QUERY_KEY });
      showSnackbar("Retention updated successfully.", "success");
      onClose();
    },
  });

  return (
    <EditDialog
      title="Traffic Retention"
      submitLabel="Save"
      pendingLabel="Saving…"
      failure="Could not update the retention"
      valid={validDays(days)}
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() => mutation.mutate({ retention_days: Number(days) })}
      onClose={onClose}
    >
      <TextField
        label="Retention (days)"
        value={days}
        onChange={(e) => setDays(e.target.value)}
        error={!validDays(days)}
        helperText="Traffic older than this is deleted. From 1 to 365."
        slotProps={{ htmlInput: { inputMode: "numeric" } }}
        required
      />
    </EditDialog>
  );
}
