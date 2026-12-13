import { t } from "../i18n";
import { api } from "./api";
import { checkUpdate, CONFIGURATION_VERSION, ConfigurationError, type ConfigurationDocument, type ConfigurationSource } from "./configuration/contract";
import { MANAGER_HEADER, sameManager, shownManager } from "./manager-choice";
import { onHubEvent, patchAssistant } from "./store";
import type { AssistantInfo } from "./types";

export const taskDisplayFields = ["verify_drawer", "review_report", "todo_detail_layout"] as const;
type Field = typeof taskDisplayFields[number];

export function taskDisplayLabsSource(manager: string, field: Field): ConfigurationSource {
  const headers = { [MANAGER_HEADER]: manager };
  const id = field.replaceAll("_", "-");
  const key = field === "todo_detail_layout" ? "todo_detail" : field;
  function document(enabled: boolean): ConfigurationDocument {
    return {
      schema_version: CONFIGURATION_VERSION, id, revision: String(enabled),
      title: t(field === "verify_drawer" ? "settings-labs.work_area" : field === "review_report" ? "settings-labs.area_task_reviews" : "settings-labs.todo_detail_area"),
      groups: [{ id, title: t("settings-labs.trial"), fields: [{
        id: field, kind: "toggle", default: true,
        title: t("settings-labs." + key + "_title"), description: t("settings-labs." + key + "_hint"),
        details: [
          { title: t("settings-labs.scope"), description: t("settings-labs.tasks_kernel_scope") },
          { title: t("settings-labs.activation"), description: t("settings-labs." + key + "_activation") },
          { title: t("settings-labs.rollback"), description: t("settings-labs." + key + "_rollback") },
        ],
      }] }],
      values: { [field]: enabled },
    };
  }
  function readState(state: AssistantInfo) {
    const enabled = state[field];
    if (state.manager !== manager || typeof enabled !== "boolean") throw new ConfigurationError("configuration_unavailable");
    if (sameManager(manager, shownManager())) patchAssistant({ [field]: enabled });
    return document(enabled);
  }
  return {
    key: "labs:" + id + ":" + manager,
    subscribe: (changed) => onHubEvent("assistant_settings", (event) => {
      if (event.manager === manager) changed();
    }),
    read: async (signal) => readState(await api<AssistantInfo>("/assistant", { headers, signal })),
    update: async (update, signal) => {
      const refused = checkUpdate(document(update.revision === "true"), update);
      if (refused) throw refused;
      const value = update.reset?.includes(field) ? true : update.changes?.[field];
      const state = await api<AssistantInfo>("/assistant", { method: "PUT", json: { [field]: value }, headers, signal });
      if (state[field] !== value) throw new ConfigurationError("configuration_unavailable");
      return readState(state);
    },
  };
}
