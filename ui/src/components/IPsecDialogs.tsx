import { useState } from "react";
import {
  Box,
  Button,
  FormControl,
  FormControlLabel,
  FormHelperText,
  FormLabel,
  MenuItem,
  Radio,
  RadioGroup,
  Stack,
  TextField,
} from "@mui/material";
import type { ReactNode } from "react";
import AddIcon from "@mui/icons-material/Add";
import { GenerateButton, RemoveRowButton } from "@/components/FieldButtons";
import EditDialog from "@/components/EditDialog";
import PemField from "@/components/PemField";
import { useOperatorUpdate } from "@/hooks/useOperatorUpdate";
import { useTouched } from "@/hooks/useTouched";
import type { IPsecAuth, KeyExchange, Operator } from "@/queries/operators";
import {
  generatePSK,
  innerError,
  ipsecForm,
  type IPsecForm,
  ipsecParams,
  isValidIPsec,
  KEY_EXCHANGES,
  MAX_OPERATOR_NETWORKS,
  networkErrors,
  pskError,
  segwAddressError,
} from "@/utils/ipsec";
import { addressRow, requiredError } from "@/utils/operators";

const fieldsetSx = { border: 0, m: 0, p: 0, minWidth: 0 };

function Pair({ wide, children }: { wide?: boolean; children: ReactNode }) {
  return (
    <Box
      sx={{
        display: "grid",
        gridTemplateColumns: wide
          ? { xs: "minmax(0, 1fr)", sm: "repeat(2, minmax(0, 1fr))" }
          : "minmax(0, 1fr)",
        columnGap: 2,
        rowGap: 2,
        alignItems: "start",
      }}
    >
      {children}
    </Box>
  );
}

export function IPsecFields({
  form,
  onChange,
  wide,
}: {
  form: IPsecForm;
  onChange: (form: IPsecForm) => void;
  wide?: boolean;
}) {
  const { touch, shown } = useTouched();
  const set = (change: Partial<IPsecForm>) => onChange({ ...form, ...change });
  const psk = form.auth === "psk";
  const segwError = shown(
    "segw",
    requiredError(form.segwAddress, segwAddressError(form.segwAddress)),
  );
  const segwIDError = psk
    ? undefined
    : shown("segwID", requiredError(form.segwID));
  const keyError = psk ? shown("psk", pskError(form)) : undefined;
  const inner4Error = shown("inner4", innerError(form.innerIPv4, 4));
  const inner6Error = shown("inner6", innerError(form.innerIPv6, 6));
  const noInner =
    form.innerIPv4.trim() === "" && form.innerIPv6.trim() === ""
      ? shown("inner4", "One IPv4 address, one IPv6 address, or both")
      : undefined;
  const nets = networkErrors(form);
  const setNetwork = (i: number, address: string) =>
    set({
      networks: form.networks.map((n, j) => (j === i ? { ...n, address } : n)),
    });

  return (
    <>
      <FormControl component="fieldset" sx={fieldsetSx}>
        <FormLabel component="legend">Authentication</FormLabel>
        <RadioGroup
          row
          value={form.auth}
          onChange={(e) => set({ auth: e.target.value as IPsecAuth })}
        >
          <FormControlLabel
            value="certificate"
            control={<Radio />}
            label="Certificate"
          />
          <FormControlLabel
            value="psk"
            control={<Radio />}
            label="Pre-shared key"
          />
        </RadioGroup>
        <FormHelperText sx={{ mx: 0 }}>
          {psk
            ? "Not recommended: use certificates when the operator supports them."
            : "Recommended. Ella MOCN and the SeGW authenticate each other with certificates."}
        </FormHelperText>
      </FormControl>
      <Pair wide={wide}>
        <TextField
          label="SeGW address"
          value={form.segwAddress}
          onChange={(e) => set({ segwAddress: e.target.value })}
          onBlur={touch("segw")}
          error={segwError !== undefined}
          helperText={
            segwError ?? "IP address, or FQDN resolved at each attempt"
          }
          required
        />
        <TextField
          label="SeGW ID"
          value={form.segwID}
          onChange={(e) => set({ segwID: e.target.value })}
          onBlur={touch("segwID")}
          error={segwIDError !== undefined}
          helperText={
            segwIDError ??
            (psk
              ? "The SeGW's IKE identity. Defaults to the SeGW address."
              : "The SeGW's IKE identity, carried by its certificate")
          }
          required={!psk}
        />
      </Pair>
      <Pair wide={wide}>
        {psk ? (
          <Stack direction="row" spacing={1} sx={{ alignItems: "flex-start" }}>
            <TextField
              label="Pre-shared key"
              value={form.psk}
              onChange={(e) => set({ psk: e.target.value })}
              onBlur={touch("psk")}
              error={keyError !== undefined}
              helperText={
                keyError ??
                (form.pskSet
                  ? "A key is stored. Leave empty to keep it."
                  : "16 to 256 characters, shared with the operator")
              }
              placeholder={form.pskSet ? "Stored" : undefined}
              required={!form.pskSet}
              autoComplete="off"
              sx={{ flex: 1 }}
              slotProps={{ htmlInput: { sx: { fontFamily: "monospace" } } }}
            />
            <GenerateButton onClick={() => set({ psk: generatePSK() })} />
          </Stack>
        ) : null}
        <TextField
          label="Local ID"
          value={form.localID}
          onChange={(e) => set({ localID: e.target.value })}
          helperText={
            psk
              ? "Ella MOCN's IKE identity. Defaults to its address; set one per operator sharing a SeGW ID."
              : "Ella MOCN's IKE identity. Defaults to the first name in its certificate."
          }
        />
      </Pair>
      {!psk && (
        <PemField
          label="Operator CA"
          value={form.operatorCA}
          onChange={(operatorCA) => set({ operatorCA })}
          maxRows={4}
          helperText="PEM: the CA certificates that sign the SeGW's certificate, or the SeGW's self-signed certificate."
          required
        />
      )}
      <FormControl component="fieldset" sx={fieldsetSx}>
        <FormLabel component="legend">Inner addresses</FormLabel>
        <FormHelperText sx={{ mx: 0, mb: 1 }}>
          Ella MOCN's addresses inside the tunnel, as agreed with the operator.
        </FormHelperText>
        <Pair wide>
          <TextField
            label="IPv4"
            value={form.innerIPv4}
            onChange={(e) => set({ innerIPv4: e.target.value })}
            onBlur={touch("inner4")}
            error={(inner4Error ?? noInner) !== undefined}
            helperText={inner4Error ?? noInner ?? " "}
          />
          <TextField
            label="IPv6"
            value={form.innerIPv6}
            onChange={(e) => set({ innerIPv6: e.target.value })}
            onBlur={touch("inner6")}
            error={inner6Error !== undefined}
            helperText={inner6Error ?? " "}
          />
        </Pair>
      </FormControl>
      <FormControl component="fieldset" sx={fieldsetSx}>
        <FormLabel component="legend">Operator networks</FormLabel>
        <FormHelperText sx={{ mx: 0, mb: 1 }}>
          The networks reached through the tunnel. They hold every MME and AMF
          address of this operator.
        </FormHelperText>
        <Stack spacing={1.5}>
          {form.networks.map((row, i) => {
            const error = shown(
              `net.${row.key}`,
              requiredError(row.address, nets[i]),
            );
            return (
              <Stack
                key={row.key}
                direction="row"
                spacing={1}
                sx={{ alignItems: "flex-start" }}
              >
                <TextField
                  label={`Network ${i + 1}`}
                  value={row.address}
                  onChange={(e) => setNetwork(i, e.target.value)}
                  onBlur={touch(`net.${row.key}`)}
                  error={error !== undefined}
                  helperText={
                    error ?? "Prefix, such as 10.45.0.0/16, or address"
                  }
                  required
                  sx={{ flex: 1 }}
                />
                <RemoveRowButton
                  label={`Remove network ${i + 1}`}
                  onClick={() =>
                    set({ networks: form.networks.filter((_, j) => j !== i) })
                  }
                  disabled={form.networks.length === 1}
                />
              </Stack>
            );
          })}
          <Box>
            <Button
              size="small"
              startIcon={<AddIcon />}
              onClick={() =>
                set({ networks: [...form.networks, addressRow()] })
              }
              disabled={form.networks.length >= MAX_OPERATOR_NETWORKS}
            >
              Add network
            </Button>
          </Box>
        </Stack>
      </FormControl>
      <TextField
        select
        label="Additional key exchange"
        value={form.additionalKE}
        onChange={(e) =>
          set({ additionalKE: e.target.value as KeyExchange | "" })
        }
        helperText="Post-quantum, after the (EC)DH one. The SeGW must support it, or the tunnel stays down."
      >
        <MenuItem value="">None</MenuItem>
        {(Object.keys(KEY_EXCHANGES) as KeyExchange[]).map((k) => (
          <MenuItem key={k} value={k}>
            {KEY_EXCHANGES[k]}
          </MenuItem>
        ))}
      </TextField>
    </>
  );
}

export function EditIPsecDialog({
  operator,
  onClose,
}: {
  operator: Operator;
  onClose: () => void;
}) {
  const [form, setForm] = useState(() => ipsecForm(operator.ipsec));
  const mutation = useOperatorUpdate(
    operator,
    operator.ipsec
      ? "IPsec saved successfully."
      : "IPsec turned on successfully.",
    onClose,
  );

  return (
    <EditDialog
      title={operator.ipsec ? "Edit IPsec" : "Use IPsec"}
      wide
      description="Ella MOCN reaches this operator's MMEs and AMFs through an IPsec tunnel to the operator's security gateway (SeGW)."
      submitLabel="Save"
      pendingLabel="Saving…"
      failure="Could not save IPsec"
      valid={isValidIPsec(form)}
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() => mutation.mutate({ ipsec: ipsecParams(form) })}
      onClose={onClose}
    >
      <IPsecFields form={form} onChange={setForm} wide />
    </EditDialog>
  );
}
