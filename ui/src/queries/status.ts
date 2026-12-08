import { apiFetch } from "@/queries/utils";

export interface Status {
  version: string;
  revision: string;
  initialized: boolean;
  user_plane_aggregation: boolean;
  encryption_key?: "file" | "pkcs11";
  encryption_locked?: boolean;
}

export const getStatus = (): Promise<Status> =>
  apiFetch<Status>("/api/v1/status");
