import { useRef } from "react";
import { Box, Button, Stack, TextField } from "@mui/material";
import UploadFileIcon from "@mui/icons-material/UploadFile";

export default function PemField({
  label,
  value,
  onChange,
  helperText,
  error,
  required,
  maxRows = 8,
  placeholder = "-----BEGIN CERTIFICATE-----",
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  helperText?: string;
  error?: boolean;
  required?: boolean;
  maxRows?: number;
  placeholder?: string;
}) {
  const input = useRef<HTMLInputElement>(null);

  const load = async (file: File | undefined) => {
    if (file) onChange(await file.text());
  };

  return (
    <Stack spacing={0.5}>
      <TextField
        label={label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        helperText={helperText}
        error={error}
        required={required}
        placeholder={placeholder}
        multiline
        minRows={3}
        maxRows={maxRows}
        slotProps={{
          htmlInput: { spellCheck: false, sx: { fontFamily: "monospace" } },
        }}
      />
      <Box>
        <Button
          size="small"
          startIcon={<UploadFileIcon />}
          onClick={() => input.current?.click()}
        >
          Load from file
        </Button>
        <input
          ref={input}
          type="file"
          hidden
          aria-label={`${label} file`}
          accept=".pem,.crt,.cer,.key,.txt"
          onChange={(e) => {
            void load(e.target.files?.[0]);
            e.target.value = "";
          }}
        />
      </Box>
    </Stack>
  );
}
