import { useState } from "react";
import { Box, Button, Menu, MenuItem, Tooltip } from "@mui/material";
import ArrowDropDownIcon from "@mui/icons-material/ArrowDropDown";

export interface Action {
  label: string;
  onClick: () => void;
  reason?: string;
}

export default function ActionsMenu({
  label,
  actions,
}: {
  label: string;
  actions: Action[];
}) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const close = () => setAnchor(null);

  return (
    <>
      <Button
        size="small"
        variant="outlined"
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={anchor !== null}
        endIcon={<ArrowDropDownIcon />}
        onClick={(e) => setAnchor(e.currentTarget)}
        sx={{ flexShrink: 0 }}
      >
        Actions
      </Button>
      <Menu
        anchorEl={anchor}
        open={anchor !== null}
        onClose={close}
        anchorOrigin={{ vertical: "bottom", horizontal: "right" }}
        transformOrigin={{ vertical: "top", horizontal: "right" }}
      >
        {actions.map((action) =>
          action.reason ? (
            <Tooltip
              key={action.label}
              title={action.reason}
              placement="left"
              arrow
              describeChild
            >
              <Box component="span">
                <MenuItem disabled>{action.label}</MenuItem>
              </Box>
            </Tooltip>
          ) : (
            <MenuItem
              key={action.label}
              onClick={() => {
                close();
                action.onClick();
              }}
            >
              {action.label}
            </MenuItem>
          ),
        )}
      </Menu>
    </>
  );
}
