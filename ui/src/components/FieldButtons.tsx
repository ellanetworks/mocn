import { Button, IconButton, Tooltip } from "@mui/material";
import DeleteIcon from "@mui/icons-material/Delete";

const FIELD_HEIGHT = 56;

export function RemoveRowButton({
  label,
  onClick,
  disabled,
}: {
  label: string;
  onClick: () => void;
  disabled?: boolean;
}) {
  return (
    <Tooltip title="Remove" arrow>
      <span>
        <IconButton
          aria-label={label}
          onClick={onClick}
          disabled={disabled}
          sx={{
            width: FIELD_HEIGHT,
            height: FIELD_HEIGHT,
            borderRadius: 1,
            flexShrink: 0,
          }}
        >
          <DeleteIcon color={disabled ? "disabled" : "primary"} />
        </IconButton>
      </span>
    </Tooltip>
  );
}

export function GenerateButton({ onClick }: { onClick: () => void }) {
  return (
    <Button
      variant="contained"
      color="primary"
      onMouseDown={(event) => event.preventDefault()}
      onClick={onClick}
      sx={{ width: 120, height: FIELD_HEIGHT, flexShrink: 0 }}
    >
      Generate
    </Button>
  );
}
