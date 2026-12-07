import { useState } from "react";
import { Box } from "@mui/material";
import {
  CSRDialog,
  GenerateCSRDialog,
  ImportCertificateDialog,
  InstallCertificateDialog,
} from "@/components/CertificateDialogs";
import ActionsMenu from "@/components/ActionsMenu";
import Panel from "@/components/Panel";
import OneLine from "@/components/OneLine";
import SettingsTable, { type SettingRow } from "@/components/SettingsTable";
import StateChip from "@/components/StateChip";
import { useQuery } from "@tanstack/react-query";
import {
  getIPsecCertificate,
  getIPsecCSR,
  type Operator,
} from "@/queries/operators";
import { certificateHint, certificateStatus } from "@/utils/certificates";
import { formatDateTime } from "@/utils/dates";

type Dialog = "generate" | "import" | "install" | "csr";

const NONE = (
  <Box component="span" sx={{ color: "text.secondary" }}>
    —
  </Box>
);

export default function IPsecCertificateCard({
  operator,
  editable,
}: {
  operator: Operator;
  editable: boolean;
}) {
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const close = () => setDialog(null);
  const ipsec = operator.ipsec;
  const stored = useQuery({
    queryKey: ["operators", operator.name, "ipsec", "stored"],
    queryFn: async () => {
      const [certificate, csr] = await Promise.all([
        getIPsecCertificate(operator.name).catch(() => undefined),
        getIPsecCSR(operator.name).catch(() => undefined),
      ]);
      return { certificate, csr };
    },
    enabled: ipsec === undefined,
  });
  const certificate = ipsec ? ipsec.certificate : stored.data?.certificate;
  const csr = ipsec ? ipsec.csr : stored.data?.csr;

  const rows: SettingRow[] = [
    {
      label: "Status",
      help: "Whether Ella MOCN has a certificate for this operator's SeGW, and whether it is still valid.",
      value: certificate ? (
        <StateChip
          state={certificateStatus(certificate)}
          hint={certificateHint(certificate)}
        />
      ) : ipsec?.auth === "certificate" ? (
        <StateChip
          state="missing"
          hint="Generate a CSR, or import a certificate."
        />
      ) : (
        <StateChip state="none" hint="Not needed with a pre-shared key." />
      ),
    },
    {
      label: "Subject",
      help: "The subject of the certificate Ella MOCN authenticates with.",
      value: certificate ? <OneLine title={certificate.subject} /> : NONE,
    },
    {
      label: "Names",
      help: "The certificate's subject alternative names. The first is Ella MOCN's default IKE identity.",
      value: certificate?.sans.length ? (
        <OneLine title={certificate.sans.join(", ")} />
      ) : (
        NONE
      ),
    },
    {
      label: "Expires",
      help: "When the certificate stops being valid.",
      value: certificate ? formatDateTime(certificate.not_after) : NONE,
    },
    {
      label: "Pending CSR",
      help: "A CSR waiting for the operator's CA to sign it. The current certificate stays in use until the signed one is installed.",
      value: csr ? <StateChip state="csr_pending" /> : NONE,
    },
  ];

  const readOnly = editable
    ? undefined
    : "Your role cannot change certificates.";
  const noCSR = csr ? undefined : "No CSR is pending.";
  const actions = (
    <ActionsMenu
      label="Certificate actions"
      actions={[
        {
          label: "Generate CSR",
          reason: readOnly,
          onClick: () => setDialog("generate"),
        },
        { label: "View CSR", reason: noCSR, onClick: () => setDialog("csr") },
        {
          label: "Install Signed Certificate",
          reason: readOnly ?? noCSR,
          onClick: () => setDialog("install"),
        },
        {
          label: "Import Certificate",
          reason: readOnly,
          onClick: () => setDialog("import"),
        },
      ]}
    />
  );

  return (
    <>
      <Panel title="Certificate" actions={actions}>
        <SettingsTable label="Certificate" rows={rows} compact />
      </Panel>
      {dialog === "generate" && (
        <GenerateCSRDialog
          operator={operator}
          onClose={close}
          onGenerated={() => setDialog("csr")}
        />
      )}
      {dialog === "import" && (
        <ImportCertificateDialog operator={operator} onClose={close} />
      )}
      {dialog === "install" && (
        <InstallCertificateDialog operator={operator} onClose={close} />
      )}
      {dialog === "csr" && (
        <CSRDialog operator={operator} editable={editable} onClose={close} />
      )}
    </>
  );
}
