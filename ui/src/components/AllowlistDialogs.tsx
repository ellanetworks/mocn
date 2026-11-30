import { useId, useState } from "react";
import {
  Box,
  Button,
  Chip,
  FormControl,
  FormControlLabel,
  FormHelperText,
  FormLabel,
  IconButton,
  MenuItem,
  Radio as RadioButton,
  RadioGroup,
  Stack,
  TextField,
  Typography,
} from "@mui/material";
import AddIcon from "@mui/icons-material/Add";
import DeleteIcon from "@mui/icons-material/Delete";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import ConfirmDialog from "@/components/ConfirmDialog";
import EditDialog from "@/components/EditDialog";
import { PLMNFields } from "@/components/OperatorDialogs";
import { useAuth } from "@/contexts/AuthContext";
import { errorMessage, useSnackbar } from "@/contexts/SnackbarContext";
import { useTouched } from "@/hooks/useTouched";
import {
  listOperators,
  type ENBIDType,
  type PLMN,
  type RANNodeType,
} from "@/queries/operators";
import {
  createAllowlistEntry,
  deleteAllowlistEntry,
  ANY_RADIO_REF,
  getAllowlistEntry,
  updateAllowlistEntry,
  type AllowlistEntry,
  type AllowlistEntryCreate,
} from "@/queries/radio_allowlist";
import { listAllRadios, radioLabel, type Radio } from "@/queries/radios";
import { ApiError } from "@/queries/utils";
import {
  addressRow,
  type AddressRow,
  ENB_ID_BITS,
  ENB_ID_TYPE_LABELS,
  enbIdError,
  formatPLMN,
  gnbIdBitLengthError,
  gnbIdError,
  isMCC,
  isMNC,
  isValidPLMNs,
  MAX_GNB_ID_BIT_LENGTH,
  maxENBID,
  maxGNBID,
  MIN_GNB_ID_BIT_LENGTH,
  plmnParams,
  plmnRow,
  plmnRows,
  type PLMNRow,
  requiredError,
} from "@/utils/operators";
import {
  ANY_RADIO_LABEL,
  canonicalPrefix,
  connectedByAnyRadio,
  hasHostBits,
  MAX_ALLOWED_ADDRESSES,
  overlaps,
  connectedRadio,
  formatEntryID,
  globalIDRef,
  isAddressOrPrefix,
  mergeRadio,
  radioEntry,
  tacError,
} from "@/utils/radioAllowlist";
import { RADIO_TYPES } from "@/utils/radios";

const ADMISSION_REFRESH_MS = 5000;

const fieldsetSx = { border: 0, m: 0, p: 0, minWidth: 0 };

const numeric = { htmlInput: { inputMode: "numeric" as const } };

const readOnly = { input: { readOnly: true } };

const ENB_ID_TYPES = Object.keys(ENB_ID_BITS) as ENBIDType[];

type EntryType = RANNodeType | "any";

const ENTRY_TYPES: EntryType[] = [
  "any",
  ...(Object.keys(RADIO_TYPES) as RANNodeType[]),
];

const ENTRY_TYPE_LABELS: Record<EntryType, string> = {
  ...RADIO_TYPES,
  any: ANY_RADIO_LABEL,
};

const useAllRadios = (enabled = true) =>
  useQuery({
    queryKey: ["radios", "all"],
    queryFn: listAllRadios,
    refetchInterval: ADMISSION_REFRESH_MS,
    enabled,
  });

const radioName = (radio: Radio) =>
  radioLabel(radio, radio.ref ?? radio.tnl_addresses.join(", "));

const ueConnections = (n: number) => `${n} UE connection${n === 1 ? "" : "s"}`;

interface ValueRow {
  key: number;
  value: string;
}

let nextKey = 0;

const valueRow = (value = ""): ValueRow => ({ key: nextKey++, value });

const sameAddress = (text: string) => {
  const [address, length] = canonicalPrefix(text).split("/");
  const full = address.includes(":") ? 128 : 32;
  return length === undefined || Number(length) === full
    ? address
    : `${address}/${Number(length)}`;
};

const addressErrors = (rows: AddressRow[]) => {
  const valid: string[] = [];
  return rows.map(({ address }, i) => {
    const trimmed = address.trim();
    if (trimmed === "") return undefined;
    if (!isAddressOrPrefix(trimmed)) return "Not an IP address or prefix";
    if (hasHostBits(trimmed)) return "Host bits set in the prefix";
    if (i >= MAX_ALLOWED_ADDRESSES) {
      return `At most ${MAX_ALLOWED_ADDRESSES} addresses`;
    }
    const other = valid.find((v) => overlaps(v, trimmed));
    if (other !== undefined) return `Overlaps ${canonicalPrefix(other)}`;
    valid.push(trimmed);
    return undefined;
  });
};

const tacErrors = (rows: ValueRow[], type: RANNodeType) => {
  const seen = new Set<string>();
  return rows.map(({ value }) => {
    const error = tacError(value, type);
    if (error || value === "") return error;
    const tac = value.toLowerCase();
    if (seen.has(tac)) return "Duplicate TAC";
    seen.add(tac);
    return undefined;
  });
};

function AddressFields({
  rows,
  onChange,
}: {
  rows: AddressRow[];
  onChange: (rows: AddressRow[]) => void;
}) {
  const { touch, shown } = useTouched();
  const errors = addressErrors(rows);
  const set = (i: number, address: string) =>
    onChange(rows.map((row, j) => (j === i ? { ...row, address } : row)));

  return (
    <FormControl component="fieldset" sx={fieldsetSx}>
      <FormLabel component="legend">Addresses</FormLabel>
      <FormHelperText sx={{ mx: 0, mb: 1 }}>
        IP addresses or prefixes the radio can connect from. Leave empty to
        allow any address.
      </FormHelperText>
      <Stack spacing={1.5}>
        {rows.map((row, i) => {
          const error = shown(
            String(row.key),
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
                label={`Address ${i + 1}`}
                value={row.address}
                onChange={(e) => set(i, e.target.value)}
                onBlur={touch(String(row.key))}
                error={error !== undefined}
                helperText={error ?? "IPv4 or IPv6 address or prefix"}
                placeholder="10.0.1.0/24"
                required
                sx={{ flex: 1 }}
              />
              <IconButton
                aria-label={`Remove address ${i + 1}`}
                onClick={() => onChange(rows.filter((_, j) => j !== i))}
                sx={{ mt: 1 }}
              >
                <DeleteIcon fontSize="small" />
              </IconButton>
            </Stack>
          );
        })}
        <Box>
          <Button
            size="small"
            startIcon={<AddIcon />}
            onClick={() => onChange([...rows, addressRow()])}
          >
            Add address
          </Button>
        </Box>
      </Stack>
    </FormControl>
  );
}

function TACFields({
  rows,
  type,
  onChange,
}: {
  rows: ValueRow[];
  type: RANNodeType;
  onChange: (rows: ValueRow[]) => void;
}) {
  const { touch, shown } = useTouched();
  const errors = tacErrors(rows, type);
  const set = (i: number, value: string) =>
    onChange(rows.map((row, j) => (j === i ? { ...row, value } : row)));

  return (
    <FormControl component="fieldset" sx={fieldsetSx}>
      <FormLabel component="legend">TACs</FormLabel>
      <FormHelperText sx={{ mx: 0, mb: 1 }}>
        Leave empty to allow any TAC.
      </FormHelperText>
      <Stack spacing={1.5}>
        {rows.map((row, i) => {
          const error = shown(
            String(row.key),
            requiredError(row.value, errors[i]),
          );
          return (
            <Stack
              key={row.key}
              direction="row"
              spacing={1}
              sx={{ alignItems: "flex-start" }}
            >
              <TextField
                label={`TAC ${i + 1}`}
                value={row.value}
                onChange={(e) => set(i, e.target.value.trim())}
                onBlur={touch(String(row.key))}
                error={error !== undefined}
                helperText={error ?? "6 hex digits"}
                placeholder="000001"
                required
                sx={{ flex: 1 }}
              />
              <IconButton
                aria-label={`Remove TAC ${i + 1}`}
                onClick={() => onChange(rows.filter((_, j) => j !== i))}
                sx={{ mt: 1 }}
              >
                <DeleteIcon fontSize="small" />
              </IconButton>
            </Stack>
          );
        })}
        <Box>
          <Button
            size="small"
            startIcon={<AddIcon />}
            onClick={() => onChange([...rows, valueRow()])}
          >
            Add TAC
          </Button>
        </Box>
      </Stack>
    </FormControl>
  );
}

function OperatorPLMNs({
  rows,
  onAdd,
}: {
  rows: PLMNRow[];
  onAdd: (plmn: PLMN) => void;
}) {
  const operators = useQuery({
    queryKey: ["operators"],
    queryFn: listOperators,
  });
  const taken = new Set(
    rows.map((row) => formatPLMN({ mcc: row.mcc, mnc: row.mnc })),
  );
  const options = new Map<string, PLMN>();
  for (const operator of operators.data ?? []) {
    for (const plmn of operator.plmns) {
      const key = formatPLMN(plmn);
      if (!taken.has(key)) options.set(key, plmn);
    }
  }
  if (options.size === 0) return null;

  return (
    <Box>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
        Operator PLMNs
      </Typography>
      <Stack direction="row" sx={{ flexWrap: "wrap", gap: 1 }}>
        {[...options].map(([key, plmn]) => (
          <Chip
            key={key}
            label={key}
            icon={<AddIcon />}
            size="small"
            variant="outlined"
            aria-label={`Add PLMN ${key}`}
            onClick={() => onAdd(plmn)}
          />
        ))}
      </Stack>
    </Box>
  );
}

function IdentityFields({
  type,
  onType,
  mcc,
  onMCC,
  mnc,
  onMNC,
  enbType,
  onENBType,
  id,
  onID,
  bitLength,
  onBitLength,
}: {
  type: EntryType;
  onType: (type: EntryType) => void;
  mcc: string;
  onMCC: (mcc: string) => void;
  mnc: string;
  onMNC: (mnc: string) => void;
  enbType: ENBIDType;
  onENBType: (type: ENBIDType) => void;
  id: string;
  onID: (id: string) => void;
  bitLength: string;
  onBitLength: (bitLength: string) => void;
}) {
  const label = useId();
  const { touch, shown } = useTouched();
  const mccError = shown(
    "mcc",
    requiredError(mcc, mcc !== "" && !isMCC(mcc) ? "3 digits" : undefined),
  );
  const mncError = shown(
    "mnc",
    requiredError(mnc, mnc !== "" && !isMNC(mnc) ? "2 or 3 digits" : undefined),
  );
  const idError = shown(
    "id",
    requiredError(
      id,
      type === "eNB" ? enbIdError(enbType, id) : gnbIdError(id, bitLength),
    ),
  );
  const bitLengthError = shown(
    "bit_length",
    requiredError(bitLength, gnbIdBitLengthError(bitLength)),
  );
  const max = type === "eNB" ? maxENBID(enbType) : maxGNBID(bitLength);

  return (
    <>
      <FormControl>
        <FormLabel id={label}>Type</FormLabel>
        <RadioGroup
          row
          aria-labelledby={label}
          value={type}
          onChange={(e) => onType(e.target.value as EntryType)}
        >
          {ENTRY_TYPES.map((t) => (
            <FormControlLabel
              key={t}
              value={t}
              control={<RadioButton />}
              label={ENTRY_TYPE_LABELS[t]}
            />
          ))}
        </RadioGroup>
      </FormControl>
      {type !== "any" && (
        <FormControl component="fieldset" sx={fieldsetSx}>
          <FormLabel component="legend" sx={{ mb: 1 }}>
            {type === "eNB" ? "Global eNB ID" : "Global gNB ID"}
          </FormLabel>
          <Stack spacing={2}>
            <Stack
              direction="row"
              spacing={1}
              sx={{ alignItems: "flex-start" }}
            >
              <TextField
                label="MCC"
                value={mcc}
                onChange={(e) => onMCC(e.target.value.trim())}
                onBlur={touch("mcc")}
                error={mccError !== undefined}
                helperText={mccError}
                placeholder="001"
                required
                slotProps={numeric}
                sx={{ flex: 1 }}
              />
              <TextField
                label="MNC"
                value={mnc}
                onChange={(e) => onMNC(e.target.value.trim())}
                onBlur={touch("mnc")}
                error={mncError !== undefined}
                helperText={mncError}
                placeholder="01"
                required
                slotProps={numeric}
                sx={{ flex: 1 }}
              />
            </Stack>
            {type === "eNB" && (
              <TextField
                select
                label="eNB ID type"
                value={enbType}
                onChange={(e) => onENBType(e.target.value as ENBIDType)}
                required
              >
                {ENB_ID_TYPES.map((t) => (
                  <MenuItem key={t} value={t}>
                    {`${ENB_ID_TYPE_LABELS[t]} (${ENB_ID_BITS[t]} bits)`}
                  </MenuItem>
                ))}
              </TextField>
            )}
            <TextField
              label={type === "eNB" ? "eNB ID" : "gNB ID"}
              value={id}
              onChange={(e) => onID(e.target.value.trim())}
              onBlur={touch("id")}
              error={idError !== undefined}
              helperText={idError ?? (max === undefined ? " " : `0 to ${max}`)}
              required
              slotProps={numeric}
            />
            {type === "gNB" && (
              <TextField
                label="gNB ID length"
                value={bitLength}
                onChange={(e) => onBitLength(e.target.value.trim())}
                onBlur={touch("bit_length")}
                error={bitLengthError !== undefined}
                helperText={
                  bitLengthError ??
                  `${MIN_GNB_ID_BIT_LENGTH} to ${MAX_GNB_ID_BIT_LENGTH} bits`
                }
                required
                slotProps={numeric}
              />
            )}
          </Stack>
        </FormControl>
      )}
    </>
  );
}

type AllowlistDraft = Omit<AllowlistEntry, "ref">;

export function AllowlistEntryDialog({
  entry,
  initial,
  onClose,
}: {
  entry?: AllowlistEntry;
  initial?: AllowlistDraft;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  const start = initial ?? entry;
  const editing = entry !== undefined;
  const fixed =
    start?.any_radio || start?.global_enb_id || start?.global_gnb_id
      ? start
      : undefined;

  const [type, setType] = useState<EntryType>(start?.type ?? "eNB");
  const [mcc, setMCC] = useState("");
  const [mnc, setMNC] = useState("");
  const [enbType, setENBType] = useState<ENBIDType>("macro");
  const [id, setID] = useState("");
  const [bitLength, setBitLength] = useState(String(MIN_GNB_ID_BIT_LENGTH));
  const [addresses, setAddresses] = useState<AddressRow[]>(() =>
    (start?.addresses ?? []).map(addressRow),
  );
  const [plmns, setPLMNs] = useState<PLMNRow[]>(() =>
    plmnRows(start?.plmns ?? []),
  );
  const [tacs, setTACs] = useState<ValueRow[]>(() =>
    (start?.tacs ?? []).map(valueRow),
  );

  const body = {
    addresses: addresses.map((row) => row.address.trim()),
    plmns: plmnParams(plmns),
    tacs: tacs.map((row) => row.value.toLowerCase()),
  };

  const identity = (): Pick<
    AllowlistEntryCreate,
    "any_radio" | "global_enb_id" | "global_gnb_id"
  > => {
    if (fixed?.any_radio || (!fixed && type === "any")) {
      return { any_radio: true };
    }
    if (fixed) {
      return fixed.global_enb_id
        ? { global_enb_id: fixed.global_enb_id }
        : { global_gnb_id: fixed.global_gnb_id };
    }
    return type !== "gNB"
      ? {
          global_enb_id: {
            plmn: { mcc, mnc },
            enb_id_type: enbType,
            enb_id: Number(id),
          },
        }
      : {
          global_gnb_id: {
            plmn: { mcc, mnc },
            gnb_id: Number(id),
            bit_length: Number(bitLength),
          },
        };
  };

  const mutation = useMutation({
    mutationFn: () =>
      entry
        ? updateAllowlistEntry(entry.ref, body)
        : createAllowlistEntry({ ...identity(), ...body }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["radio-allowlist"] });
      void queryClient.invalidateQueries({ queryKey: ["radios"] });
      showSnackbar(
        editing
          ? "Allowlist entry updated successfully."
          : "Allowlist entry added.",
        "success",
      );
      onClose();
    },
  });

  const identityValid =
    fixed !== undefined ||
    type === "any" ||
    (isMCC(mcc) &&
      isMNC(mnc) &&
      id !== "" &&
      (type === "eNB"
        ? enbIdError(enbType, id) === undefined
        : gnbIdBitLengthError(bitLength) === undefined &&
          gnbIdError(id, bitLength) === undefined));
  const nodeType: RANNodeType = fixed?.type ?? (type === "eNB" ? "eNB" : "gNB");
  const valid =
    identityValid &&
    addresses.every((row) => row.address.trim() !== "") &&
    addressErrors(addresses).every((e) => e === undefined) &&
    (plmns.length === 0 || isValidPLMNs(plmns)) &&
    tacs.every((row) => row.value !== "") &&
    tacErrors(tacs, nodeType).every((e) => e === undefined);
  const unchanged =
    entry !== undefined &&
    initial === undefined &&
    JSON.stringify({ ...body, addresses: body.addresses.map(sameAddress) }) ===
      JSON.stringify({
        addresses: entry.addresses.map(sameAddress),
        plmns: entry.plmns,
        tacs: entry.tacs,
      });

  const addPLMN = (plmn: PLMN) => {
    const blank = plmns.findIndex((row) => row.mcc === "" && row.mnc === "");
    setPLMNs(
      blank === -1
        ? [...plmns, plmnRow(plmn.mcc, plmn.mnc)]
        : plmns.map((row, i) =>
            i === blank ? { ...row, mcc: plmn.mcc, mnc: plmn.mnc } : row,
          ),
    );
  };

  return (
    <EditDialog
      title={editing ? "Edit Allowlist Entry" : "Add Allowlist Entry"}
      fixedHeight
      {...(editing
        ? { submitLabel: "Save", pendingLabel: "Saving…" }
        : { submitLabel: "Add", pendingLabel: "Adding…" })}
      failure={
        editing
          ? "Could not update the allowlist entry"
          : "Could not add the allowlist entry"
      }
      valid={valid && !unchanged}
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() => mutation.mutate()}
      onClose={onClose}
    >
      {fixed?.any_radio ? (
        <Typography variant="body2" color="text.secondary">
          Matches any radio within the addresses, PLMNs and TACs below.
        </Typography>
      ) : fixed?.type ? (
        <Stack direction="row" spacing={1}>
          <TextField
            label="Type"
            value={RADIO_TYPES[fixed.type]}
            slotProps={readOnly}
            sx={{ flex: 1 }}
          />
          <TextField
            label={fixed.type === "eNB" ? "Global eNB ID" : "Global gNB ID"}
            value={formatEntryID(fixed)}
            slotProps={readOnly}
            sx={{ flex: 2 }}
          />
        </Stack>
      ) : (
        <IdentityFields
          type={type}
          onType={setType}
          mcc={mcc}
          onMCC={setMCC}
          mnc={mnc}
          onMNC={setMNC}
          enbType={enbType}
          onENBType={setENBType}
          id={id}
          onID={setID}
          bitLength={bitLength}
          onBitLength={setBitLength}
        />
      )}
      <AddressFields rows={addresses} onChange={setAddresses} />
      <PLMNFields
        rows={plmns}
        onChange={setPLMNs}
        optional
        hint="Leave empty to allow any PLMN."
      />
      <OperatorPLMNs rows={plmns} onAdd={addPLMN} />
      <TACFields rows={tacs} type={nodeType} onChange={setTACs} />
    </EditDialog>
  );
}

export function RemoveAllowlistEntryDialog({
  entry,
  onClose,
}: {
  entry: AllowlistEntry;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  const radios = useAllRadios();
  const anyRadio = useAllowlistEntry(ANY_RADIO_REF, !entry.any_radio);
  const loading = radios.isPending || (!entry.any_radio && anyRadio.isPending);
  const remove = useMutation({
    mutationFn: () => deleteAllowlistEntry(entry.ref),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["radio-allowlist"] });
      void queryClient.invalidateQueries({ queryKey: ["radios"] });
      showSnackbar("Allowlist entry removed.", "success");
      onClose();
    },
    onError: (error) => {
      showSnackbar(
        `Failed to remove the allowlist entry: ${errorMessage(error)}`,
        "error",
      );
      onClose();
    },
  });
  const id = formatEntryID(entry);

  let consequence = "";
  if (loading) {
    consequence = " Checking the connected radios…";
  } else if (radios.isError || anyRadio.isError) {
    consequence =
      " Could not check which connected radios would be disconnected.";
  } else if (entry.any_radio) {
    const affected = connectedByAnyRadio(radios.data ?? []);
    if (affected.length > 0) {
      consequence = ` These connected radios are only allowed by this entry and will be disconnected: ${affected
        .map((r) => `${radioName(r)} (${ueConnections(r.ue_connections)})`)
        .join(", ")}.`;
    }
  } else {
    const radio = connectedRadio(radios.data ?? [], entry.ref);
    if (radio && !anyRadio.data) {
      consequence = ` ${radioName(radio)} is connected and will be disconnected, with its ${ueConnections(radio.ue_connections)}.`;
    } else if (radio) {
      consequence = ` ${radioName(radio)} is connected and stays connected only if the Any radio entry matches it.`;
    }
  }

  return (
    <ConfirmDialog
      title="Remove Allowlist Entry"
      description={`Remove ${id} from the allowlist?${consequence}`}
      confirmLabel="Remove"
      pendingLabel="Removing…"
      pending={remove.isPending}
      confirmDisabled={loading}
      onConfirm={() => remove.mutate()}
      onClose={onClose}
    />
  );
}

const isNotFound = (error: unknown) =>
  error instanceof ApiError && error.status === 404;

const useAllowlistEntry = (ref: string | undefined, enabled = true) =>
  useQuery({
    queryKey: ["radio-allowlist", "entry", ref],
    queryFn: async () => {
      try {
        return await getAllowlistEntry(ref!);
      } catch (error) {
        if (isNotFound(error)) return null;
        throw error;
      }
    },
    enabled: enabled && ref !== undefined,
    retry: false,
  });

export function AllowRadioButton({ radio }: { radio: Radio }) {
  const auth = useAuth();
  const [open, setOpen] = useState(false);
  const ref = globalIDRef(radio);
  const visible =
    auth.can("radio:update") &&
    ref !== undefined &&
    radio.admission !== undefined &&
    radio.admission !== "allowed";
  const entry = useAllowlistEntry(ref, visible);

  if (!visible) return null;

  if (entry.isError) {
    return (
      <Typography variant="body2" color="error">
        Could not check the allowlist: {errorMessage(entry.error)}
      </Typography>
    );
  }

  return (
    <>
      <Button
        variant="contained"
        color="success"
        disabled={entry.isPending}
        onClick={() => setOpen(true)}
      >
        {entry.data ? "Edit allowlist entry" : "Add to allowlist"}
      </Button>
      {open &&
        entry.data !== undefined &&
        (entry.data ? (
          <AllowlistEntryDialog
            entry={entry.data}
            initial={mergeRadio(entry.data, radio)}
            onClose={() => setOpen(false)}
          />
        ) : (
          <AllowlistEntryDialog
            initial={radioEntry(radio)}
            onClose={() => setOpen(false)}
          />
        ))}
    </>
  );
}
