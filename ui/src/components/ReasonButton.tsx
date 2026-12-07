import { Box, Button, Tooltip, type ButtonProps } from "@mui/material";

export default function ReasonButton({
  reason,
  label,
  ...props
}: ButtonProps & { reason?: string; label: string }) {
  if (!reason)
    return (
      <Button {...props} aria-label={props["aria-label"] ?? label}>
        {props.children ?? label}
      </Button>
    );
  return (
    <Tooltip title={reason} arrow describeChild>
      <Box
        component="span"
        tabIndex={0}
        aria-label={`${props["aria-label"] ?? label}: ${reason}`}
        sx={{ flexShrink: 0 }}
      >
        <Button {...props} disabled tabIndex={-1}>
          {props.children ?? label}
        </Button>
      </Box>
    </Tooltip>
  );
}
