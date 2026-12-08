import { Fragment } from "react";
import { Box, Link } from "@mui/material";
import { Link as RouterLink } from "react-router-dom";
import OneLine from "@/components/OneLine";
import type { Peer } from "@/utils/signallingMessages";

const MAX_LISTED = 3;

export default function Peers({
  peers,
  noun,
}: {
  peers: Peer[];
  noun?: string;
}) {
  const names = peers.map((p) => p.label).join(", ");
  if (noun && peers.length > MAX_LISTED) {
    return (
      <OneLine title={names}>
        {peers.length} {noun}
      </OneLine>
    );
  }
  return (
    <OneLine title={names}>
      {peers.map((p, i) => (
        <Fragment key={`${p.kind}|${p.to ?? ""}|${p.label}`}>
          {i > 0 && ", "}
          {p.to ? (
            <Link
              component={RouterLink}
              to={p.to}
              variant="body2"
              onClick={(e) => e.stopPropagation()}
              sx={{ color: "link", textDecoration: "underline" }}
            >
              {p.label}
            </Link>
          ) : (
            <Box
              component="span"
              sx={{ color: p.kind === "mocn" ? "text.secondary" : undefined }}
            >
              {p.label}
            </Box>
          )}
        </Fragment>
      ))}
    </OneLine>
  );
}
