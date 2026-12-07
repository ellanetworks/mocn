import { useId, useState, type ReactNode } from "react";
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
  Switch,
  TextField,
  Tooltip,
} from "@mui/material";
import AddIcon from "@mui/icons-material/Add";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RemoveRowButton } from "@/components/FieldButtons";
import ConfirmDialog from "@/components/ConfirmDialog";
import EditDialog from "@/components/EditDialog";
import { IPsecFields } from "@/components/IPsecDialogs";
import { errorMessage, useSnackbar } from "@/contexts/SnackbarContext";
import { useOperatorUpdate } from "@/hooks/useOperatorUpdate";
import { useTouched } from "@/hooks/useTouched";
import { getStatus } from "@/queries/status";
import { ipsecForm, ipsecParams, isValidIPsec } from "@/utils/ipsec";
import {
  CORE_NODE_KINDS,
  type CoreNode,
  type CoreNodeKind,
  createOperator,
  type ENBIDType,
  type Operator,
} from "@/queries/operators";
import {
  addressErrors,
  addressRow,
  type AddressRow,
  CORE_NODE_KIND_LABELS,
  coreNodeKey,
  ENB_ID_BITS,
  ENB_ID_TYPE_LABELS,
  enbIdError,
  formatPLMN,
  gnbIdBitLengthError,
  gnbIdError,
  isValidAddresses,
  isValidName,
  isValidPLMNs,
  MAX_GNB_ID_BIT_LENGTH,
  MAX_PLMNS,
  maxENBID,
  maxGNBID,
  MIN_GNB_ID_BIT_LENGTH,
  OPERATOR_ENB_ID_TYPES,
  nameError,
  parsePLMN,
  plmnErrors,
  plmnParams,
  plmnRow,
  plmnRows,
  type PLMNRow,
  PWS_HELP,
  requiredError,
} from "@/utils/operators";

const fieldsetSx = { border: 0, m: 0, p: 0, minWidth: 0 };

const numeric = { htmlInput: { inputMode: "numeric" as const } };

function NameField({
  value,
  onChange,
}: {
  value: string;
  onChange: (value: string) => void;
}) {
  const { touch, shown } = useTouched();
  const error = shown("name", requiredError(value, nameError(value)));
  return (
    <TextField
      label="Name"
      value={value}
      onChange={(e) => onChange(e.target.value)}
      onBlur={touch("name")}
      error={error !== undefined}
      helperText={error ?? " "}
      required
    />
  );
}

export function PLMNFields({
  rows,
  onChange,
  optional,
  hint,
}: {
  rows: PLMNRow[];
  onChange: (rows: PLMNRow[]) => void;
  optional?: boolean;
  hint?: string;
}) {
  const { touch, shown } = useTouched();
  const errors = plmnErrors(rows);
  const set = (index: number, change: Partial<PLMNRow>) =>
    onChange(rows.map((row, i) => (i === index ? { ...row, ...change } : row)));

  return (
    <FormControl component="fieldset" sx={fieldsetSx}>
      <FormLabel component="legend" sx={{ mb: hint ? 0 : 1 }}>
        PLMNs
      </FormLabel>
      {hint && <FormHelperText sx={{ mx: 0, mb: 1 }}>{hint}</FormHelperText>}
      <Stack spacing={1.5}>
        {rows.map((row, index) => {
          const mccError = shown(
            `${row.key}.mcc`,
            requiredError(row.mcc, errors[index]?.mcc),
          );
          const mncError = shown(
            `${row.key}.mnc`,
            requiredError(row.mnc, errors[index]?.mnc),
          );
          return (
            <Stack
              key={row.key}
              direction="row"
              spacing={1}
              sx={{ alignItems: "flex-start" }}
            >
              <TextField
                label="MCC"
                value={row.mcc}
                onChange={(e) => set(index, { mcc: e.target.value.trim() })}
                onBlur={touch(`${row.key}.mcc`)}
                error={mccError !== undefined}
                helperText={mccError ?? " "}
                placeholder="001"
                required
                slotProps={numeric}
                sx={{ flex: 1 }}
              />
              <TextField
                label="MNC"
                value={row.mnc}
                onChange={(e) => set(index, { mnc: e.target.value.trim() })}
                onBlur={touch(`${row.key}.mnc`)}
                error={mncError !== undefined}
                helperText={mncError ?? " "}
                placeholder="01"
                required
                slotProps={numeric}
                sx={{ flex: 1 }}
              />
              <RemoveRowButton
                label={`Remove PLMN ${index + 1}`}
                onClick={() => onChange(rows.filter((_, i) => i !== index))}
                disabled={!optional && rows.length === 1}
              />
            </Stack>
          );
        })}
        <Box>
          <Button
            size="small"
            startIcon={<AddIcon />}
            onClick={() => onChange([...rows, plmnRow()])}
            disabled={rows.length >= MAX_PLMNS}
          >
            Add PLMN
          </Button>
          {rows.length >= MAX_PLMNS && (
            <FormHelperText>At most {MAX_PLMNS} PLMNs</FormHelperText>
          )}
        </Box>
      </Stack>
    </FormControl>
  );
}

function PLMNSelect({
  value,
  options,
  onChange,
  disabled,
}: {
  value: string;
  options: string[];
  onChange: (value: string) => void;
  disabled?: boolean;
}) {
  return (
    <TextField
      select
      label="PLMN"
      value={options.includes(value) ? value : ""}
      onChange={(e) => onChange(e.target.value)}
      disabled={disabled}
      required
    >
      {options.map((option) => (
        <MenuItem key={option} value={option}>
          {option}
        </MenuItem>
      ))}
    </TextField>
  );
}

export function CreateOperatorDialog({
  onClose,
  onCreated,
}: {
  onClose: () => void;
  onCreated: (name: string) => void;
}) {
  const queryClient = useQueryClient();
  const { showSnackbar } = useSnackbar();
  const [name, setName] = useState("");
  const [plmns, setPLMNs] = useState<PLMNRow[]>(() => [plmnRow()]);
  const [useIPsec, setUseIPsec] = useState(false);
  const [ipsec, setIPsec] = useState(() => ipsecForm());

  const mutation = useMutation({
    mutationFn: createOperator,
    onSuccess: (_result, operator) => {
      void queryClient.invalidateQueries({ queryKey: ["operators"] });
      showSnackbar("Operator created successfully.", "success");
      onClose();
      onCreated(operator.name);
    },
  });

  return (
    <EditDialog
      title="Create Operator"
      submitLabel="Create"
      pendingLabel="Creating…"
      failure="Could not create the operator"
      valid={
        isValidName(name) &&
        isValidPLMNs(plmns) &&
        (!useIPsec || isValidIPsec(ipsec))
      }
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() =>
        mutation.mutate({
          name: name.trim(),
          pws_operator: false,
          plmns: plmnParams(plmns),
          mmes: [],
          amfs: [],
          ipsec: useIPsec ? ipsecParams(ipsec) : undefined,
        })
      }
      onClose={onClose}
    >
      <NameField value={name} onChange={setName} />
      <PLMNFields rows={plmns} onChange={setPLMNs} />
      <FormControlLabel
        control={
          <Switch
            checked={useIPsec}
            onChange={(e) => setUseIPsec(e.target.checked)}
          />
        }
        label="Use IPsec"
      />
      {useIPsec && <IPsecFields form={ipsec} onChange={setIPsec} />}
    </EditDialog>
  );
}

function IdentitySwitch({
  label,
  set,
  blocked,
  onSet,
}: {
  label: string;
  set: boolean;
  blocked?: string;
  onSet: (set: boolean) => void;
}) {
  const control = (
    <Switch
      checked={set}
      onChange={(e) => onSet(e.target.checked)}
      disabled={blocked !== undefined}
    />
  );
  return blocked ? (
    <Tooltip title={blocked} arrow describeChild>
      <Box
        component="span"
        tabIndex={0}
        aria-label={`${label}: ${blocked}`}
        sx={{ alignSelf: "flex-start" }}
      >
        <FormControlLabel control={control} label={label} disabled />
      </Box>
    </Tooltip>
  ) : (
    <FormControlLabel control={control} label={label} />
  );
}

const blockedBy = (set: boolean, count: number, kind: string) =>
  set && count > 0
    ? `Delete this operator's ${kind}s before you remove this identity.`
    : undefined;

interface ENBForm {
  set: boolean;
  plmn: string;
  type: ENBIDType;
  id: string;
}

interface GNBForm {
  set: boolean;
  plmn: string;
  id: string;
  bitLength: string;
}

const enbForm = (operator: Operator): ENBForm => {
  const enb = operator.global_enb_id;
  return {
    set: enb !== undefined,
    plmn: enb ? formatPLMN(enb.plmn) : "",
    type: enb?.enb_id_type ?? "macro",
    id: enb ? String(enb.enb_id) : "",
  };
};

const gnbForm = (operator: Operator): GNBForm => {
  const gnb = operator.global_gnb_id;
  return {
    set: gnb !== undefined,
    plmn: gnb ? formatPLMN(gnb.plmn) : "",
    id: gnb ? String(gnb.gnb_id) : "",
    bitLength: String(gnb?.bit_length ?? MIN_GNB_ID_BIT_LENGTH),
  };
};

const isValidENB = (f: ENBForm, options: string[]) =>
  !f.set ||
  (options.includes(f.plmn) &&
    f.id !== "" &&
    enbIdError(f.type, f.id) === undefined);

const isValidGNB = (f: GNBForm, options: string[]) =>
  !f.set ||
  (options.includes(f.plmn) &&
    f.id !== "" &&
    gnbIdBitLengthError(f.bitLength) === undefined &&
    gnbIdError(f.id, f.bitLength) === undefined);

const plmnOptions = (rows: PLMNRow[]) => {
  const errors = plmnErrors(rows);
  return rows
    .filter((r, i) => r.mcc && r.mnc && !errors[i]?.mcc && !errors[i]?.mnc)
    .map((r) => formatPLMN({ mcc: r.mcc, mnc: r.mnc }));
};

function IdentityFieldset({
  legend,
  children,
}: {
  legend: string;
  children: ReactNode;
}) {
  return (
    <FormControl component="fieldset" sx={fieldsetSx}>
      <FormLabel component="legend" sx={{ mb: 1 }}>
        {legend}
      </FormLabel>
      <Stack spacing={2}>{children}</Stack>
    </FormControl>
  );
}

function ENBFields({
  form,
  options,
  blocked,
  onChange,
}: {
  form: ENBForm;
  options: string[];
  blocked?: string;
  onChange: (form: ENBForm) => void;
}) {
  const { touch, shown } = useTouched();
  const set = (change: Partial<ENBForm>) => onChange({ ...form, ...change });
  const idShown = shown(
    "enb.id",
    requiredError(form.id, enbIdError(form.type, form.id)),
  );

  return (
    <IdentityFieldset legend="4G Gateway Identity">
      <IdentitySwitch
        label="Set a Global eNB ID"
        set={form.set}
        blocked={blocked}
        onSet={(on) => set({ set: on, plmn: form.plmn || options[0] || "" })}
      />
      <PLMNSelect
        value={form.plmn}
        options={options}
        onChange={(plmn) => set({ plmn })}
        disabled={!form.set}
      />
      <TextField
        select
        label="eNB ID type"
        value={form.type}
        onChange={(e) => set({ type: e.target.value as ENBIDType })}
        disabled={!form.set}
        helperText=" "
        required
      >
        {OPERATOR_ENB_ID_TYPES.map((t) => (
          <MenuItem key={t} value={t}>
            {`${ENB_ID_TYPE_LABELS[t]} (${ENB_ID_BITS[t]} bits)`}
          </MenuItem>
        ))}
      </TextField>
      <TextField
        label="eNB ID"
        value={form.id}
        onChange={(e) => set({ id: e.target.value.trim() })}
        onBlur={touch("enb.id")}
        disabled={!form.set}
        error={form.set && idShown !== undefined}
        helperText={(form.set && idShown) || `0 to ${maxENBID(form.type)}`}
        required
        slotProps={numeric}
      />
    </IdentityFieldset>
  );
}

function GNBFields({
  form,
  options,
  blocked,
  onChange,
}: {
  form: GNBForm;
  options: string[];
  blocked?: string;
  onChange: (form: GNBForm) => void;
}) {
  const { touch, shown } = useTouched();
  const set = (change: Partial<GNBForm>) => onChange({ ...form, ...change });
  const max = maxGNBID(form.bitLength);
  const bitLengthShown = shown(
    "gnb.bit_length",
    requiredError(form.bitLength, gnbIdBitLengthError(form.bitLength)),
  );
  const idShown = shown(
    "gnb.id",
    requiredError(form.id, gnbIdError(form.id, form.bitLength)),
  );

  return (
    <IdentityFieldset legend="5G Gateway Identity">
      <IdentitySwitch
        label="Set a Global gNB ID"
        set={form.set}
        blocked={blocked}
        onSet={(on) => set({ set: on, plmn: form.plmn || options[0] || "" })}
      />
      <PLMNSelect
        value={form.plmn}
        options={options}
        onChange={(plmn) => set({ plmn })}
        disabled={!form.set}
      />
      <TextField
        label="gNB ID length"
        value={form.bitLength}
        onChange={(e) => set({ bitLength: e.target.value.trim() })}
        onBlur={touch("gnb.bit_length")}
        disabled={!form.set}
        error={form.set && bitLengthShown !== undefined}
        helperText={
          (form.set && bitLengthShown) ||
          `${MIN_GNB_ID_BIT_LENGTH} to ${MAX_GNB_ID_BIT_LENGTH} bits`
        }
        required
        slotProps={numeric}
      />
      <TextField
        label="gNB ID"
        value={form.id}
        onChange={(e) => set({ id: e.target.value.trim() })}
        onBlur={touch("gnb.id")}
        disabled={!form.set}
        error={form.set && idShown !== undefined}
        helperText={
          (form.set && idShown) || (max === undefined ? " " : `0 to ${max}`)
        }
        required
        slotProps={numeric}
      />
    </IdentityFieldset>
  );
}

export function EditOverviewDialog({
  operator,
  pwsEditable,
  onClose,
  onRenamed,
}: {
  operator: Operator;
  pwsEditable: boolean;
  onClose: () => void;
  onRenamed: (name: string) => void;
}) {
  const [name, setName] = useState(operator.name);
  const [pws, setPWS] = useState(operator.pws_operator);
  const [plmns, setPLMNs] = useState(() => plmnRows(operator.plmns));
  const [enb, setENB] = useState(() => enbForm(operator));
  const [gnb, setGNB] = useState(() => gnbForm(operator));
  const options = plmnOptions(plmns);
  const mutation = useOperatorUpdate(
    operator,
    "Operator saved successfully.",
    (saved) => {
      onClose();
      if (saved.name !== operator.name) onRenamed(saved.name);
    },
  );

  return (
    <EditDialog
      title="Edit Operator"
      wide
      submitLabel="Save"
      pendingLabel="Saving…"
      failure="Could not save the operator"
      valid={
        isValidName(name) &&
        isValidPLMNs(plmns) &&
        isValidENB(enb, options) &&
        isValidGNB(gnb, options)
      }
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() =>
        mutation.mutate({
          name: name.trim(),
          plmns: plmnParams(plmns),
          pws_operator: pws,
          global_enb_id: enb.set
            ? {
                plmn: parsePLMN(enb.plmn),
                enb_id_type: enb.type,
                enb_id: Number(enb.id),
              }
            : undefined,
          global_gnb_id: gnb.set
            ? {
                plmn: parsePLMN(gnb.plmn),
                gnb_id: Number(gnb.id),
                bit_length: Number(gnb.bitLength),
              }
            : undefined,
        })
      }
      onClose={onClose}
    >
      <Box sx={PAIR_SX}>
        <NameField value={name} onChange={setName} />
        <Box sx={{ pt: 1 }}>
          <Tooltip title={PWS_HELP} arrow describeChild>
            <FormControlLabel
              control={
                <Switch
                  checked={pws}
                  onChange={(e) => setPWS(e.target.checked)}
                  disabled={!pwsEditable}
                />
              }
              label="PWS operator"
            />
          </Tooltip>
        </Box>
      </Box>
      <PLMNFields rows={plmns} onChange={setPLMNs} />
      <Box sx={PAIR_SX}>
        <ENBFields
          form={enb}
          options={options}
          blocked={blockedBy(
            operator.global_enb_id !== undefined,
            operator.mmes.length,
            "MME",
          )}
          onChange={setENB}
        />
        <GNBFields
          form={gnb}
          options={options}
          blocked={blockedBy(
            operator.global_gnb_id !== undefined,
            operator.amfs.length,
            "AMF",
          )}
          onChange={setGNB}
        />
      </Box>
    </EditDialog>
  );
}

const PAIR_SX = {
  display: "grid",
  gridTemplateColumns: {
    xs: "minmax(0, 1fr)",
    sm: "repeat(2, minmax(0, 1fr))",
  },
  columnGap: 3,
  rowGap: 2,
  alignItems: "start",
} as const;

export const NODE_IDENTITY_MISSING: Record<CoreNodeKind, string> = {
  MME: "Set the 4G gateway identity (Global eNB ID) first.",
  AMF: "Set the 5G gateway identity (Global gNB ID) first.",
};

function CoreNodeKindField({
  value,
  available,
  onChange,
}: {
  value: CoreNodeKind;
  available: Record<CoreNodeKind, boolean>;
  onChange: (kind: CoreNodeKind) => void;
}) {
  const label = useId();
  return (
    <FormControl>
      <FormLabel id={label}>Type</FormLabel>
      <RadioGroup
        row
        aria-labelledby={label}
        value={value}
        onChange={(e) => onChange(e.target.value as CoreNodeKind)}
      >
        {CORE_NODE_KINDS.map((kind) => (
          <Tooltip
            key={kind}
            title={available[kind] ? "" : NODE_IDENTITY_MISSING[kind]}
            describeChild
          >
            <FormControlLabel
              value={kind}
              control={<Radio />}
              label={CORE_NODE_KIND_LABELS[kind]}
              disabled={!available[kind]}
            />
          </Tooltip>
        ))}
      </RadioGroup>
    </FormControl>
  );
}

export function CoreNodeDialog({
  operator,
  kind: editedKind,
  node: editing,
  onClose,
}: {
  operator: Operator;
  kind?: CoreNodeKind;
  node?: CoreNode;
  onClose: () => void;
}) {
  const available: Record<CoreNodeKind, boolean> = {
    MME: Boolean(operator.global_enb_id),
    AMF: Boolean(operator.global_gnb_id),
  };
  const [chosenKind, setKind] = useState<CoreNodeKind>(
    available.MME ? "MME" : "AMF",
  );
  const kind = editedKind ?? chosenKind;
  const nodes: CoreNode[] = kind === "MME" ? operator.mmes : operator.amfs;
  const [rows, setRows] = useState<AddressRow[]>(() =>
    editing ? editing.tnl_addresses.map(addressRow) : [addressRow()],
  );
  const editedKey = editing && coreNodeKey(editing);
  const existing = nodes.filter((n) => coreNodeKey(n) !== editedKey);
  const mutation = useOperatorUpdate(
    operator,
    editing ? `${kind} updated successfully.` : `${kind} added successfully.`,
    onClose,
  );

  const { touch, shown } = useTouched();
  const errors = addressErrors(rows, existing);
  const set = (i: number, address: string) =>
    setRows(rows.map((row, j) => (j === i ? { ...row, address } : row)));
  const node = { tnl_addresses: rows.map((row) => row.address.trim()) };
  const next =
    editedKey === undefined
      ? [...nodes, node]
      : nodes.map((n) => (coreNodeKey(n) === editedKey ? node : n));
  const unchanged =
    editing !== undefined &&
    editing.tnl_addresses.join("\n") === node.tnl_addresses.join("\n");

  return (
    <EditDialog
      title={editing ? `Edit ${kind}` : "Add Core Node"}
      {...(editing ? {} : { submitLabel: "Add", pendingLabel: "Adding…" })}
      failure={`Could not ${editing ? "update" : "add"} the ${kind}`}
      valid={!unchanged && available[kind] && isValidAddresses(rows, existing)}
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() =>
        mutation.mutate(kind === "MME" ? { mmes: next } : { amfs: next })
      }
      onClose={onClose}
    >
      {!editing && (
        <CoreNodeKindField
          value={kind}
          available={available}
          onChange={setKind}
        />
      )}
      <FormControl component="fieldset" sx={fieldsetSx}>
        <FormLabel component="legend" sx={{ mb: 1 }}>
          Addresses
        </FormLabel>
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
                  helperText={error ?? "IPv4 or IPv6 address"}
                  required
                  sx={{ flex: 1 }}
                />
                <RemoveRowButton
                  label={`Remove address ${i + 1}`}
                  onClick={() => setRows(rows.filter((_, j) => j !== i))}
                  disabled={rows.length === 1}
                />
              </Stack>
            );
          })}
          <Box>
            <Button
              size="small"
              startIcon={<AddIcon />}
              onClick={() => setRows([...rows, addressRow()])}
            >
              Add address
            </Button>
          </Box>
        </Stack>
      </FormControl>
    </EditDialog>
  );
}

export function EditUserPlaneDialog({
  operator,
  onClose,
}: {
  operator: Operator;
  onClose: () => void;
}) {
  const current = operator.user_plane;
  const { data: status } = useQuery({
    queryKey: ["status"],
    queryFn: getStatus,
    staleTime: Infinity,
  });
  const available = status?.user_plane_aggregation ?? false;
  const [aggregation, setAggregation] = useState(current?.aggregation ?? true);
  const mutation = useOperatorUpdate(
    operator,
    "User plane saved successfully.",
    onClose,
  );

  return (
    <EditDialog
      title="Edit User Plane"
      description="With user-plane aggregation, this operator's subscriber traffic goes through Ella MOCN, so the operator sees Ella MOCN's address instead of the radios'."
      submitLabel="Save"
      pendingLabel="Saving…"
      failure="Could not save the user plane"
      valid
      pending={mutation.isPending}
      error={mutation.error}
      onSubmit={() =>
        mutation.mutate({
          user_plane: { aggregation: available && aggregation },
        })
      }
      onClose={onClose}
    >
      <Tooltip
        title={
          available
            ? ""
            : "User-plane aggregation is not enabled on this Ella MOCN."
        }
      >
        <span>
          <FormControlLabel
            disabled={!available}
            control={
              <Switch
                checked={available && aggregation}
                onChange={(e) => setAggregation(e.target.checked)}
              />
            }
            label="User-plane aggregation"
          />
        </span>
      </Tooltip>
    </EditDialog>
  );
}

export function DeleteDialog({
  operator,
  title,
  description,
  change,
  message,
  failure,
  onClose,
}: {
  operator: Operator;
  title: string;
  description: string;
  change: Partial<Operator>;
  message: string;
  failure: string;
  onClose: () => void;
}) {
  const { showSnackbar } = useSnackbar();
  const mutation = useOperatorUpdate(operator, message, onClose);

  return (
    <ConfirmDialog
      title={title}
      description={description}
      confirmLabel="Delete"
      pendingLabel="Deleting…"
      pending={mutation.isPending}
      onConfirm={() =>
        mutation.mutate(change, {
          onError: (error) => {
            showSnackbar(`${failure}: ${errorMessage(error)}`, "error");
            onClose();
          },
        })
      }
      onClose={onClose}
    />
  );
}
