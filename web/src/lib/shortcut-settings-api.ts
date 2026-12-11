import { api, credentialOwner } from "./api";
import { currentPlatform, type Overrides } from "./shortcuts";

export interface ShortcutSwap {
  action: string;
  with: string;
  action_before: string;
  action_after: string;
  with_before: string;
  with_after: string;
}

export interface AccountShortcuts {
  overrides: Overrides;
  bindings: Record<string, string>;
  defaults: Record<string, string>;
  swaps: ShortcutSwap[];
  can_write: boolean;
}

const path = () => `/web/shortcuts?platform=${currentPlatform()}`;
export const readShortcutSettings = () => api<AccountShortcuts>(path());

/** Omitted actions stay unchanged; null resets one and an empty object resets all. */
export async function writeShortcutSettings(overrides: Record<string, string | null>): Promise<AccountShortcuts> {
  const owner = credentialOwner();
  const saved = await api<AccountShortcuts>(path(), { method: "PUT", json: { overrides } });
  if (owner === credentialOwner()) window.dispatchEvent(new CustomEvent("persona:web-shortcuts", { detail: saved }));
  return saved;
}
