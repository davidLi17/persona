// Settings › Labs source for reusing dependency build caches between Git worktrees (worktree_build_cache).
// Off by default. When on, a new worktree starts from a copy-on-write clone of the main checkout's build caches
// (APFS on Mac, Btrfs/XFS on Linux) or, on ext4, from hard links to read-only third-party packages only.
// Turning it off is lossless: new worktrees build their own caches again and existing ones are left untouched.
// Wired to GET/PUT /api/v1/assistant with the compare-and-swap `expected_worktree_build_cache` field.
import { t } from "../i18n";
import { api, ApiError } from "./api";
import { checkUpdate, CONFIGURATION_VERSION, ConfigurationError, type ConfigurationDocument, type ConfigurationSource } from "./configuration/contract";
import { MANAGER_HEADER, sameManager, shownManager } from "./manager-choice";
import { onHubEvent, patchAssistant } from "./store";

type Field = "worktree_build_cache" | "mac_prevent_idle_sleep";
type Settings = { manager?: string } & Partial<Record<Field, boolean>>;

export function worktreeBuildCacheLabsSource(manager: string): ConfigurationSource {
  return nodeSetting(manager, "worktree_build_cache");
}

export function macPreventIdleSleepLabsSource(manager: string): ConfigurationSource {
  return nodeSetting(manager, "mac_prevent_idle_sleep");
}

function nodeSetting(manager: string, field: Field): ConfigurationSource {
  const id = "assistant-" + field.replaceAll("_", "-");
  function document(state: Settings, saved = false): ConfigurationDocument {
    if (state.manager !== manager) throw new ConfigurationError("configuration_unavailable");
    // Older managers omit the field: show the switch off and read-only until the assistant is updated.
    const supported = typeof state[field] === "boolean";
    return {
      schema_version: CONFIGURATION_VERSION,
      id,
      revision: String(state[field] === true),
      title: t("settings-labs.area_agents"),
      groups: [{
        id: field.replaceAll("_", "-"),
        title: t("settings-labs.trial"),
        fields: [{
          id: field,
          kind: "toggle",
          default: false,
          title: t(`settings-labs.${field}_title`),
          description: t(`settings-labs.${field}_hint`),
          ...(!supported && { read_only: true, disabled_reason: t(`settings-labs.${field}_unsupported`) }),
          details: [
            { title: t("settings-labs.scope"), description: t(`settings-labs.${field}_scope`) },
            { title: t("settings-labs.activation"), description: t(`settings-labs.${field}_activation`) },
            { title: t("settings-labs.rollback"), description: t(`settings-labs.${field}_rollback`) },
          ],
        }],
      }],
      values: { [field]: state[field] === true },
      ...(saved && { notices: { [field]: { kind: "info", message: t(`settings-labs.${field}_saved`) } } }),
    };
  }

  const headers = { [MANAGER_HEADER]: manager };
  return {
    key: `labs:${id}:${manager}`,
    // Another tab or device changed the assistant's settings: re-read so the switch stays in sync.
    subscribe: (changed) =>
      onHubEvent("assistant_settings", (event) => {
        if (event.manager === manager) changed();
      }),
    read: async (signal) => document(await api<Settings>("/assistant", { headers, signal })),
    update: async (update, signal) => {
      const expected = update.revision === "true";
      const refused = checkUpdate(document({ manager, [field]: expected }), update);
      if (refused) throw refused;
      const value = update.reset?.includes(field) ? false : update.changes?.[field] === true;
      try {
        const state = await api<Settings>("/assistant", {
          method: "PUT",
          headers,
          signal,
          json: { [field]: value, ["expected_" + field]: expected },
        });
        if (state[field] !== value) throw new ConfigurationError("configuration_unavailable");
        if (sameManager(manager, shownManager())) patchAssistant({ [field]: state[field] });
        return document(state, true);
      } catch (e) {
        if (e instanceof ApiError) throw ConfigurationError.fromBody(e.body, e.status);
        throw e;
      }
    },
  };
}
