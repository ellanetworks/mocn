import type { ReactNode } from "react";
import { Box, Card, Divider, Typography } from "@mui/material";

export default function Panel({
  title,
  actions,
  children,
}: {
  title?: string;
  actions?: ReactNode;
  children: ReactNode;
}) {
  return (
    <Card variant="outlined">
      {title && (
        <>
          <Box
            sx={{
              px: 2,
              minHeight: 48,
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              gap: 2,
            }}
          >
            <Typography
              variant="subtitle1"
              component="h3"
              sx={{ fontWeight: 600 }}
            >
              {title}
            </Typography>
            {actions}
          </Box>
          <Divider />
        </>
      )}
      {children}
    </Card>
  );
}
