// Account shortcut state: startup read, settings saves and the hub's web_shortcuts pushes share one runtime snapshot.
import { useSyncExternalStore } from "react";
import { api, credentialOwner, subscribeCredentialOwner } from "./api";
import { fromShownManager, onManagerChoice, shownManager } from "./manager-choice";
import { onHubEvent } from "./store";
import { applyShortcutOverrides, currentPlatform, getBindings, type Bindings, type Overrides } from "./shortcuts";

export interface ShortcutSwap {
  action: string;
  with: string;
  action_before: string;
  action_after: string;
  with_before: string;
  with_after: string;
}

export interface ShortcutSettings {
  overrides: Overrides;
  bindings?: Bindings;
  defaults?: Bindings;
  swaps: ShortcutSwap[];
  can_write: boolean;
}

export interface ShortcutSettingsState {
  settings?: ShortcutSettings;
  loading: boolean;
  error?: unknown;
}

let state: ShortcutSettingsState = { loading: true };
let revision = 0;
const listeners = new Set<() => void>();
const scope = () => `${credentialOwner()}|${shownManager()}`;
const path = () => `/web/shortcuts?platform=${currentPlatform()}`;
const publish = () => listeners.forEach((f) => f());
export const getShortcutSettings = () => state;
const subscribe = (f: () => void) => { listeners.add(f); return () => { listeners.delete(f); }; };

/** Also used by the settings page when its own request returns. */
export function applyShortcutSettings(settings: ShortcutSettings) {
  revision++;
  applyShortcutOverrides(settings.overrides);
  state = { settings: { ...settings, bindings: getBindings() }, loading: false };
  publish();
}

export async function refreshShortcutSettings(): Promise<void> {
  const owner = scope();
  const at = ++revision;
  try {
    const settings = await api<ShortcutSettings>(path());
    if (scope() === owner && revision === at) applyShortcutSettings(settings);
  } catch (error) {
    if (scope() !== owner || revision !== at) return;
    state = { ...state, loading: false, error };
    publish();
  }
}

/** The hub resolves occupied chords atomically and returns the final account snapshot, including swaps. */
export async function saveShortcutOverrides(overrides: Record<string, string | null>): Promise<ShortcutSettings> {
  const owner = scope();
  const settings = await api<ShortcutSettings>(path(), { method: "PUT", json: { overrides } });
  if (scope() === owner) applyShortcutSettings(settings);
  return settings;
}

export function useShortcutSettings(): ShortcutSettingsState {
  return useSyncExternalStore(subscribe, getShortcutSettings, getShortcutSettings);
}

/** Mounted once with the shell, including the Windows desktop shell's web client. */
export function startShortcutSettings(): () => void {
  let owner = scope();
  const changedOwner = () => {
    const next = scope();
    if (next === owner) return;
    owner = next;
    revision++;
    state = { loading: true };
    applyShortcutOverrides({});
    publish();
    void refreshShortcutSettings();
  };
  const off = [
    subscribeCredentialOwner(changedOwner),
    onManagerChoice(changedOwner),
    onHubEvent("hello", () => void refreshShortcutSettings()),
    onHubEvent("web_shortcuts", (msg) => {
      if (!fromShownManager(msg)) return;
      applyShortcutSettings({
        ...state.settings,
        overrides: msg.overrides as Overrides,
        swaps: (msg.swaps ?? []) as ShortcutSwap[],
        can_write: state.settings?.can_write ?? false,
      });
    }),
  ];
  const visible = () => { if (document.visibilityState === "visible") void refreshShortcutSettings(); };
  // The settings surface publishes its successful HTTP response on the same page, before the socket echo arrives.
  const saved = (event: Event) => applyShortcutSettings((event as CustomEvent<ShortcutSettings>).detail);
  window.addEventListener("persona:web-shortcuts", saved);
  document.addEventListener("visibilitychange", visible);
  void refreshShortcutSettings();
  return () => {
    revision++;
    off.forEach((f) => f());
    window.removeEventListener("persona:web-shortcuts", saved);
    document.removeEventListener("visibilitychange", visible);
  };
}
