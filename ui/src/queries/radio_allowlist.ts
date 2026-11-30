import type {
  GlobalENBID,
  GlobalGNBID,
  PLMN,
  RANNodeType,
} from "@/queries/operators";
import {
  apiFetch,
  type Page,
  type PageParams,
  withQuery,
} from "@/queries/utils";

export const ANY_RADIO_REF = "any";

export interface AllowlistEntry {
  ref: string;
  any_radio: boolean;
  type?: RANNodeType;
  global_enb_id?: GlobalENBID;
  global_gnb_id?: GlobalGNBID;
  addresses: string[];
  plmns: PLMN[];
  tacs: string[];
}

export interface AllowlistEntryUpdate {
  addresses: string[];
  plmns: PLMN[];
  tacs: string[];
}

export interface AllowlistEntryCreate extends AllowlistEntryUpdate {
  any_radio?: boolean;
  global_enb_id?: GlobalENBID;
  global_gnb_id?: GlobalGNBID;
}

const entryUrl = (ref: string) =>
  `/api/v1/radio-allowlist/${encodeURIComponent(ref)}`;

export const listAllowlist = ({ page = 1, perPage = 25 }: PageParams = {}) =>
  apiFetch<Page<AllowlistEntry>>(
    withQuery("/api/v1/radio-allowlist", { page, per_page: perPage }),
  );

export const getAllowlistEntry = (ref: string): Promise<AllowlistEntry> =>
  apiFetch<AllowlistEntry>(entryUrl(ref));

export const createAllowlistEntry = (
  entry: AllowlistEntryCreate,
): Promise<AllowlistEntry> =>
  apiFetch<AllowlistEntry>("/api/v1/radio-allowlist", {
    method: "POST",
    body: entry,
  });

export const updateAllowlistEntry = (
  ref: string,
  entry: AllowlistEntryUpdate,
): Promise<AllowlistEntry> =>
  apiFetch<AllowlistEntry>(entryUrl(ref), { method: "PUT", body: entry });

export const deleteAllowlistEntry = async (ref: string): Promise<void> => {
  await apiFetch(entryUrl(ref), { method: "DELETE" });
};
