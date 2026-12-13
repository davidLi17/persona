// Settings categories contributed by enabled feature modules (core/module-host.ts `settingsTabs`): loaded with Settings
// rather than on the first screen.
import type { State } from "../lib/store";
import { registeredModules, moduleState, type ModuleSettingsTab } from "./module-host";

/** The enabled modules' Settings categories. */
export function enabledSettingsTabs(s?: Pick<State, "features" | "loaded">, manager?: string): (ModuleSettingsTab & { module: string })[] {
  return registeredModules().filter((d) => moduleState(d, s, manager) === "on").flatMap((d) => (d.settingsTabs ?? []).map((tab) => ({ ...tab, module: d.id })));
}
