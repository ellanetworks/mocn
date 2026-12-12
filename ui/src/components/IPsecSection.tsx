import { useState } from "react";
import { Box, Stack, Typography } from "@mui/material";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import ConfirmDialog from "@/components/ConfirmDialog";
import { EditIPsecDialog } from "@/components/IPsecDialogs";
import OneLine from "@/components/OneLine";
import IPsecCertificateCard from "@/components/IPsecCertificateCard";
import Panel from "@/components/Panel";
import ReasonButton from "@/components/ReasonButton";
import SectionHeader from "@/components/SectionHeader";
import SettingsTable, { type SettingRow } from "@/components/SettingsTable";
import StateChip from "@/components/StateChip";
import { errorMessage, useSnackbar } from "@/contexts/SnackbarContext";
import { useOperatorUpdate } from "@/hooks/useOperatorUpdate";
import { type Operator, resetIPsec } from "@/queries/operators";
import { formatDateTime } from "@/utils/dates";
import { IPSEC_REASONS, IPSEC_STATUS_HELP, KEY_EXCHANGES } from "@/utils/ipsec";

const NONE = "—";

const muted = (text: string) => (
  <Box component="span" sx={{ color: "text.secondary" }}>
    {text}
  </Box>
);

export default function IPsecSection({
  operator,
  editable,
}: {
  operator: Operator;
  editable: boolean;
}) {
  const [dialog, setDialog] = useState<"edit" | "off" | "reset" | null>(null);
  const close = () => setDialog(null);
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  const ipsec = operator.ipsec;
  const status = ipsec?.status;
  const turnOff = useOperatorUpdate(
    operator,
    "IPsec turned off successfully.",
    close,
  );
  const reset = useMutation({
    mutationFn: () => resetIPsec(operator.name),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["operators"] });
      showSnackbar("IPsec tunnel reset.", "success");
      close();
    },
    onError: (error) => {
      showSnackbar(
        `Could not reset the tunnel: ${errorMessage(error)}`,
        "error",
      );
      close();
    },
  });

  const off = ipsec ? undefined : "IPsec is off.";
  const actions = editable && (
    <Stack direction="row" spacing={1} sx={{ flexShrink: 0 }}>
      <ReasonButton
        size="small"
        variant="outlined"
        label="Edit"
        aria-label="Edit IPsec"
        onClick={() => setDialog("edit")}
      />
      <ReasonButton
        size="small"
        variant="outlined"
        label="Reset"
        reason={off}
        onClick={() => setDialog("reset")}
      />
      <ReasonButton
        size="small"
        variant="outlined"
        color="error"
        label="Turn Off"
        reason={off}
        onClick={() => setDialog("off")}
      />
    </Stack>
  );

  const rows: SettingRow[] = [
    {
      label: "Status",
      help: IPSEC_STATUS_HELP,
      value: !ipsec ? (
        <StateChip
          state="off"
          hint="Ella MOCN reaches this operator's MMEs and AMFs without IPsec."
        />
      ) : status ? (
        <StateChip
          state={status.state}
          hint={
            <>
              {status.error && (
                <Box>
                  {status.reason ? `${IPSEC_REASONS[status.reason]}: ` : ""}
                  {status.error}
                </Box>
              )}
              <Box>Since {formatDateTime(status.since, { seconds: true })}</Box>
            </>
          }
        />
      ) : (
        NONE
      ),
    },
    {
      label: "SeGW",
      help: "The operator's security gateway, and the address in use or last tried.",
      value: ipsec ? (
        <OneLine
          title={
            status?.segw_address && status.segw_address !== ipsec.segw.address
              ? `${ipsec.segw.address} (${status.segw_address})`
              : ipsec.segw.address
          }
        />
      ) : (
        NONE
      ),
    },
    {
      label: "SeGW ID",
      help: "The SeGW's IKE identity.",
      value: !ipsec ? (
        NONE
      ) : ipsec.segw.id ? (
        <OneLine title={ipsec.segw.id} />
      ) : (
        muted("SeGW address")
      ),
    },
    {
      label: "Authentication",
      help: "How Ella MOCN and the SeGW authenticate each other.",
      value: !ipsec
        ? NONE
        : ipsec.auth === "psk"
          ? "Pre-shared key"
          : "Certificate",
    },
    {
      label: "Additional Key Exchange",
      help: "The post-quantum key exchange performed after the (EC)DH one.",
      value: !ipsec
        ? NONE
        : ipsec.additional_key_exchange
          ? KEY_EXCHANGES[ipsec.additional_key_exchange]
          : muted("None"),
    },
    {
      label: "Local ID",
      help: "Ella MOCN's IKE identity.",
      value: !ipsec ? (
        NONE
      ) : ipsec.local_id ? (
        <OneLine title={ipsec.local_id} />
      ) : (
        muted("Default")
      ),
    },
    {
      label: "Inner Addresses",
      help: "Ella MOCN's addresses inside the tunnel.",
      value: ipsec ? (
        <OneLine title={ipsec.inner_addresses.join(", ")} />
      ) : (
        NONE
      ),
    },
    {
      label: "Operator Networks",
      help: "The networks reached through the tunnel.",
      value: ipsec ? (
        <OneLine title={ipsec.operator_networks.join(", ")} />
      ) : (
        NONE
      ),
    },
    {
      label: "SeGW Certificate",
      help: "The certificate the SeGW authenticated with, while the tunnel is up.",
      value: status?.peer_certificate ? (
        <Box sx={{ minWidth: 0, py: 0.5 }}>
          <OneLine title={status.peer_certificate.subject} />
          <Typography variant="body2" color="text.secondary">
            Expires {formatDateTime(status.peer_certificate.not_after)}
          </Typography>
        </Box>
      ) : (
        NONE
      ),
    },
  ];

  return (
    <>
      <SectionHeader
        id="ipsec-title"
        title="IPsec"
        description="The tunnel to this operator's security gateway (SeGW)."
      />
      <Box
        sx={{
          display: "grid",
          gridTemplateColumns: {
            xs: "minmax(0, 1fr)",
            lg: "repeat(2, minmax(0, 1fr))",
          },
          gap: 3,
        }}
      >
        <Panel title="Tunnel" actions={actions}>
          <SettingsTable label="IPsec" rows={rows} compact />
        </Panel>
        <IPsecCertificateCard operator={operator} editable={editable} />
      </Box>
      {dialog === "edit" && (
        <EditIPsecDialog operator={operator} onClose={close} />
      )}
      {dialog === "reset" && (
        <ConfirmDialog
          title="Reset IPsec Tunnel"
          description="Close the tunnel and connect again, resolving the SeGW address again. This operator's phones lose service until the tunnel is back."
          confirmLabel="Reset"
          pendingLabel="Resetting…"
          pending={reset.isPending}
          onConfirm={() => reset.mutate()}
          onClose={close}
        />
      )}
      {dialog === "off" && (
        <ConfirmDialog
          title="Turn Off IPsec"
          description="Close the tunnel. Ella MOCN then reaches this operator's MMEs and AMFs without IPsec."
          confirmLabel="Turn Off"
          pendingLabel="Turning off…"
          pending={turnOff.isPending}
          onConfirm={() =>
            turnOff.mutate(
              { ipsec: undefined },
              {
                onError: (error) => {
                  showSnackbar(
                    `Could not turn off IPsec: ${errorMessage(error)}`,
                    "error",
                  );
                  close();
                },
              },
            )
          }
          onClose={close}
        />
      )}
    </>
  );
}
