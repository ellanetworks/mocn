import { useState } from "react";
import {
  Box,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogContentText,
  DialogTitle,
  FormControl,
  FormHelperText,
  FormLabel,
  Stack,
  TextField,
} from "@mui/material";
import AddIcon from "@mui/icons-material/Add";
import DownloadIcon from "@mui/icons-material/Download";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RemoveRowButton } from "@/components/FieldButtons";
import ConfirmDialog from "@/components/ConfirmDialog";
import CopyButton from "@/components/CopyButton";
import EditDialog from "@/components/EditDialog";
import PemField from "@/components/PemField";
import { errorMessage, useSnackbar } from "@/contexts/SnackbarContext";
import { useTouched } from "@/hooks/useTouched";
import {
  createIPsecCSR,
  deleteIPsecCSR,
  getIPsecCSR,
  installIPsecCertificate,
  type Operator,
} from "@/queries/operators";
import {
  isValidSANs,
  MAX_SANS,
  sanErrors,
  subjectError,
} from "@/utils/certificates";
import { addressRow, type AddressRow, requiredError } from "@/utils/operators";

const fieldsetSx = { border: 0, m: 0, p: 0, minWidth: 0 };

const CHAIN_HELP =
  "PEM: the certificate first, then each CA certificate that signs the one before.";

function useCertificateMutation<T, R>(
  fn: (body: T) => Promise<R>,
  message: string,
  onDone: (result: R) => void,
) {
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  return useMutation({
    mutationFn: fn,
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: ["operators"] });
      showSnackbar(message, "success");
      onDone(result);
    },
  });
}

export function GenerateCSRDialog({
  operator,
  onClose,
  onGenerated,
}: {
  operator: Operator;
  onClose: () => void;
  onGenerated: () => void;
}) {
  const current = operator.ipsec?.certificate;
  const [subject, setSubject] = useState(current?.subject ?? "");
  const [sans, setSANs] = useState<AddressRow[]>(() =>
    (current?.sans.length ? current.sans : [""]).map(addressRow),
  );
  const { touch, shown } = useTouched();
  const mutation = useCertificateMutation(
    (body: { subject: string; sans: string[] }) =>
      createIPsecCSR(operator.name, body),
    "Private key and CSR generated.",
    () => {
      onClose();
      onGenerated();
    },
  );
  const subjectShown = shown(
    "subject",
    requiredError(subject, subjectError(subject)),
  );
  const errors = sanErrors(sans);
  const set = (i: number, address: string) =>
    setSANs(sans.map((row, j) => (j === i ? { ...row, address } : row)));

  return (
    <EditDialog
      title={current ? "Renew Certificate" : "Generate CSR"}
      description={
        current
          ? "Ella MOCN generates a new private key and a CSR. The current certificate stays in use until you install the signed one."
          : "Ella MOCN generates a private key that never leaves it, and a certificate signing request (CSR) for the operator's CA to sign."
      }
      submitLabel="Generate"
      pendingLabel="Generating…"
      failure="Could not generate the CSR"
      valid={
        subject.trim() !== "" &&
        subjectError(subject) === undefined &&
        isValidSANs(sans)
      }
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() =>
        mutation.mutate({
          subject: subject.trim(),
          sans: sans.map((s) => s.address.trim()),
        })
      }
      onClose={onClose}
    >
      <TextField
        label="Subject"
        value={subject}
        onChange={(e) => setSubject(e.target.value)}
        onBlur={touch("subject")}
        error={subjectShown !== undefined}
        helperText={subjectShown ?? "A DN with CN, and O or DC"}
        placeholder="CN=mocn.neutralhost.example,O=Neutral Host"
        required
      />
      <FormControl component="fieldset" sx={fieldsetSx}>
        <FormLabel component="legend">Subject alternative names</FormLabel>
        <FormHelperText sx={{ mx: 0, mb: 1 }}>
          DNS names and IP addresses. The first is Ella MOCN's default IKE
          identity.
        </FormHelperText>
        <Stack spacing={1.5}>
          {sans.map((row, i) => {
            const error = shown(
              `san.${row.key}`,
              requiredError(row.address, errors[i]),
            );
            return (
              <Stack
                key={row.key}
                direction="row"
                spacing={1}
                sx={{ alignItems: "flex-start" }}
              >
                <TextField
                  label={`Name ${i + 1}`}
                  value={row.address}
                  onChange={(e) => set(i, e.target.value)}
                  onBlur={touch(`san.${row.key}`)}
                  error={error !== undefined}
                  helperText={error ?? "DNS name or IP address"}
                  required
                  sx={{ flex: 1 }}
                />
                <RemoveRowButton
                  label={`Remove name ${i + 1}`}
                  onClick={() => setSANs(sans.filter((_, j) => j !== i))}
                  disabled={sans.length === 1}
                />
              </Stack>
            );
          })}
          <Box>
            <Button
              size="small"
              startIcon={<AddIcon />}
              onClick={() => setSANs([...sans, addressRow()])}
              disabled={sans.length >= MAX_SANS}
            >
              Add name
            </Button>
          </Box>
        </Stack>
      </FormControl>
    </EditDialog>
  );
}

export function ImportCertificateDialog({
  operator,
  onClose,
}: {
  operator: Operator;
  onClose: () => void;
}) {
  const [chain, setChain] = useState("");
  const [key, setKey] = useState("");
  const mutation = useCertificateMutation(
    (body: { certificate_chain: string; private_key: string }) =>
      installIPsecCertificate(operator.name, body),
    "Certificate imported successfully.",
    onClose,
  );

  return (
    <EditDialog
      title="Import Certificate"
      description="Import a certificate chain and its unencrypted private key. It replaces the current certificate."
      submitLabel="Import"
      pendingLabel="Importing…"
      failure="Could not import the certificate"
      valid={chain.includes("BEGIN CERTIFICATE") && key.includes("PRIVATE KEY")}
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() =>
        mutation.mutate({
          certificate_chain: chain.trim(),
          private_key: key.trim(),
        })
      }
      onClose={onClose}
    >
      <PemField
        label="Certificate chain"
        value={chain}
        onChange={setChain}
        helperText={CHAIN_HELP}
        required
      />
      <PemField
        label="Private key"
        value={key}
        onChange={setKey}
        helperText="Unencrypted PEM: PKCS#8, PKCS#1 or SEC 1."
        placeholder="-----BEGIN PRIVATE KEY-----"
        required
      />
    </EditDialog>
  );
}

export function InstallCertificateDialog({
  operator,
  onClose,
}: {
  operator: Operator;
  onClose: () => void;
}) {
  const [chain, setChain] = useState("");
  const mutation = useCertificateMutation(
    (certificate_chain: string) =>
      installIPsecCertificate(operator.name, { certificate_chain }),
    "Certificate installed successfully.",
    onClose,
  );

  return (
    <EditDialog
      title="Install Signed Certificate"
      description="Paste the certificate the CA signed for the pending CSR. The tunnel switches to it without dropping traffic."
      submitLabel="Install"
      pendingLabel="Installing…"
      failure="Could not install the certificate"
      valid={chain.includes("BEGIN CERTIFICATE")}
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() => mutation.mutate(chain.trim())}
      onClose={onClose}
    >
      <PemField
        label="Certificate chain"
        value={chain}
        onChange={setChain}
        helperText={CHAIN_HELP}
        required
      />
    </EditDialog>
  );
}

export function CSRDialog({
  operator,
  editable,
  onClose,
}: {
  operator: Operator;
  editable: boolean;
  onClose: () => void;
}) {
  const [deleting, setDeleting] = useState(false);
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  const csr = useQuery({
    queryKey: ["operators", "csr", operator.name],
    queryFn: () => getIPsecCSR(operator.name),
  });
  const text = csr.data?.csr ?? "";
  const remove = useMutation({
    mutationFn: () => deleteIPsecCSR(operator.name),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["operators"] });
      showSnackbar("CSR deleted successfully.", "success");
      onClose();
    },
    onError: (error) => {
      showSnackbar(`Could not delete the CSR: ${errorMessage(error)}`, "error");
      setDeleting(false);
    },
  });
  const download = () => {
    const url = URL.createObjectURL(
      new Blob([text], { type: "application/pkcs10" }),
    );
    const a = document.createElement("a");
    a.href = url;
    a.download = `${operator.name}.csr`;
    a.click();
    URL.revokeObjectURL(url);
  };

  if (deleting)
    return (
      <ConfirmDialog
        title="Delete CSR"
        description="Delete the pending CSR and its private key. A certificate signed for it can no longer be installed."
        confirmLabel="Delete"
        pendingLabel="Deleting…"
        pending={remove.isPending}
        onConfirm={() => remove.mutate()}
        onClose={() => setDeleting(false)}
      />
    );

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>Pending CSR</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <DialogContentText>
            Send this CSR to the operator's CA, then install the certificate it
            signs.
          </DialogContentText>
          <TextField
            label="CSR"
            value={text}
            multiline
            minRows={6}
            maxRows={12}
            slotProps={{
              htmlInput: {
                readOnly: true,
                spellCheck: false,
                sx: { fontFamily: "monospace" },
              },
            }}
          />
          <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
            <Button
              startIcon={<DownloadIcon />}
              onClick={download}
              disabled={text === ""}
            >
              Download
            </Button>
            <CopyButton value={text} label="CSR" />
          </Stack>
        </Stack>
      </DialogContent>
      <DialogActions>
        {editable && (
          <Button
            color="error"
            onClick={() => setDeleting(true)}
            sx={{ mr: "auto" }}
          >
            Delete CSR
          </Button>
        )}
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
}
