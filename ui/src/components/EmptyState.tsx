import type { ReactNode } from "react";
import { Box, Typography } from "@mui/material";

export default function EmptyState({
  primaryText,
  secondaryText,
}: {
  primaryText: string;
  secondaryText: ReactNode;
}) {
  return (
    <Box sx={{ p: 2, mt: 4, mx: "auto", width: "100%", maxWidth: 640 }}>
      <Typography variant="h6" component="p" gutterBottom>
        {primaryText}
      </Typography>
      <Typography variant="body1">{secondaryText}</Typography>
    </Box>
  );
}
