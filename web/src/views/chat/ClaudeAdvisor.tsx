import { createContext, useContext, useEffect, useState } from "react";
import { api, errorText } from "../../lib/api";
import { modelName, providerModels } from "../../lib/launcher-models";
import type { ModelProvider } from "../../lib/model-config";
import { providerTitle } from "../../lib/provider-names";
import { refreshAssistant } from "../../lib/store";
import type { AssistantInfo } from "../../lib/types";
import { Menu, toast, useMenu, type MenuItem } from "../../ui/atoms";

export const AskAdvisor = createContext<((tool: string) => void) | undefined>(undefined);

export function advisorName(model: string) {
  if (model.startsWith("gpt-")) return model.replace(/^gpt-([\d.]+)-(\w)(.*)$/, (_, version, first, rest) => "GPT-" + version + " " + first.toUpperCase() + rest);
  return model.replace(/^claude-([a-z]+)-(\d+)(?:-(\d+))?$/, (_, family: string, major: string, minor?: string) =>
    family[0].toUpperCase() + family.slice(1) + " " + major + (minor ? "." + minor : ""));
}

export function ClaudeAdvisor({ assistant, machine, model, label }: { assistant: AssistantInfo; machine: string; model: string; label?: string }) {
  const menu = useMenu();
  const ask = useContext(AskAdvisor);
  const [saving, setSaving] = useState(false);
  const [providers, setProviders] = useState<ModelProvider[]>([]);
  useEffect(() => {
    if (!menu.anchor) return;
    let open = true;
    void api<ModelProvider[]>("/assistant?view=advisor-launchers&machine=" + encodeURIComponent(machine))
      .then((rows) => { if (open) setProviders(rows); })
      .catch((e) => { if (open) toast(errorText(e), "error"); });
    return () => { open = false; };
  }, [machine, menu.anchor]);
  const ranks = assistant.claude_advisor_ranks;
  if (!ranks) return null;
  const id = model.toLowerCase().replace(/\[1m\]$/, "");
  const rank = ranks[id] ?? ranks[Object.keys(ranks).find((key) => advisorName(key) === label) ?? ""];
  const native = rank ? Object.keys(ranks).filter((id) => ranks[id] >= Math.max(2, rank)).sort((a, b) => ranks[b] - ranks[a]) : [];
  const raw = assistant.advisor_model ?? "";
  const saved = raw.startsWith("gpt-") && !raw.includes(":") ? "codex:" + raw : raw;
  const routed = saved.includes(":");
  const active = assistant.advisor_enabled && (routed || native.includes(saved));
  const selected = saved.slice(saved.indexOf(":") + 1);

  function launcherItem(provider: ModelProvider, index: number): MenuItem {
    const name = provider.id.slice("launcher.".length);
    const prefix = name + ":";
    const label = providerTitle({ name, display_name: provider.name });
    return {
      key: provider.id, label, divider: index === 0, checked: active && saved.startsWith(prefix), onSelect: () => {},
      children: async () => {
        const list = provider.kind === "launcher" ? await providerModels(provider.id, { machine }) : null;
        const rows = list?.models.length ? list.models : provider.models ?? [];
        const choices = rows.length && !list?.locked ? rows : [{ id: provider.model || "default", name: provider.model || "跟随启动器默认" }];
        return choices.map((row) => {
          const key = prefix + row.id;
          return { key, label: modelName(row), checked: active && saved === key, onSelect: () => save(key) };
        });
      },
    };
  }

  async function save(id: string) {
    setSaving(true);
    try {
      await api("/assistant", { method: "PUT", json: { advisor_enabled: Boolean(id), ...(id && { advisor_model: id }) } });
      await refreshAssistant();
    } catch (error) {
      toast(errorText(error), "error");
    } finally {
      setSaving(false);
    }
  }

  const style = "h-7 shrink-0 rounded-full px-2 @max-[420px]/composer:px-1 whitespace-nowrap text-[12px] font-medium hover:bg-hover disabled:opacity-50";
  return <>
    {active && <button type="button" data-ask-advisor aria-label="问问顾问" className={style + " text-accent"} disabled={saving || !ask} onClick={() => ask?.(routed ? "Persona 的 consult_advisor" : "advisor")}>问问<span className="@max-[420px]/composer:hidden">顾问</span></button>}
    <button type="button" className={style + " text-ink-2"} aria-label="顾问模型" aria-haspopup="menu" aria-expanded={!!menu.anchor} disabled={saving} onClick={menu.open}>
      顾问<span className="@[560px]:inline-block hidden max-w-44 truncate align-middle"> · {active ? advisorName(selected) : "关"}</span> ﹀
    </button>
    {menu.anchor && <Menu anchor={menu.anchor} onClose={menu.close} align="right" side="top" items={[
      { key: "off", label: "关闭顾问", checked: !assistant.advisor_enabled, onSelect: () => save("") },
      ...native.map((id) => ({ key: id, label: advisorName(id), checked: active && saved === id, onSelect: () => save(id) })),
      ...providers.map(launcherItem),
    ]} />}
  </>;
}
