import { Chip } from "@mui/material";

const GENERATION: Record<string, string> = { NGAP: "5G", S1AP: "4G" };

export default function ProtocolChip({ protocol }: { protocol: string }) {
  const generation = GENERATION[protocol];
  return (
    <Chip
      size="small"
      label={generation ? `${protocol} (${generation})` : protocol}
    />
  );
}
