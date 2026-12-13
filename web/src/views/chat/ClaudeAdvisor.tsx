import { createContext, useContext, useState } from "react";
import { api, errorText } from "../../lib/api";
import { refreshAssistant } from "../../lib/store";
import type { AssistantInfo } from "../../lib/types";
import { Menu, toast, useMenu } from "../../ui/atoms";

export const AskAdvisor = createContext<((tool: string) => void) | undefined>(undefined);

export function advisorName(model: string) {
  if (model.startsWith("gpt-")) return model.replace(/^gpt-([\d.]+)-(\w)(.*)$/, (_, version, first, rest) => "GPT-" + version + " " + first.toUpperCase() + rest);
  return model.replace(/^claude-([a-z]+)-(\d+)(?:-(\d+))?$/, (_, family: string, major: string, minor?: string) =>
    family[0].toUpperCase() + family.slice(1) + " " + major + (minor ? "." + minor : ""));
}

export function ClaudeAdvisor({ assistant, model, label }: { assistant: AssistantInfo; model: string; label?: string }) {
  const menu = useMenu();
  const ask = useContext(AskAdvisor);
  const [saving, setSaving] = useState(false);
  const ranks = assistant.claude_advisor_ranks;
  if (!ranks) return null;
  const id = model.toLowerCase().replace(/\[1m\]$/, "");
  const rank = ranks[id] ?? ranks[Object.keys(ranks).find((key) => advisorName(key) === label) ?? ""];
  const native = rank ? Object.keys(ranks).filter((id) => ranks[id] >= Math.max(2, rank)).sort((a, b) => ranks[b] - ranks[a]) : [];
  const codex = assistant.codex_advisors ?? [];
  const choices = [...native, ...codex];
  if (!choices.length) return null;
  const saved = assistant.claude_advisor_model ?? "";
  const active = assistant.claude_advisor_enabled && choices.includes(saved);

  async function save(id: string) {
    setSaving(true);
    try {
      await api("/assistant", { method: "PUT", json: { claude_advisor_enabled: Boolean(id), ...(id && { claude_advisor_model: id }) } });
      await refreshAssistant();
    } catch (error) {
      toast(errorText(error), "error");
    } finally {
      setSaving(false);
    }
  }

  const style = "h-7 shrink-0 rounded-full px-2 text-[12px] font-medium hover:bg-hover disabled:opacity-50";
  return <>
    {active && <button type="button" className={style + " text-accent"} disabled={saving || !ask} onClick={() => ask?.(codex.includes(saved) ? "Persona 的 consult_advisor（按系统提示使用完整路径命令或直接调用）" : "advisor")}>问问顾问</button>}
    <button type="button" className={style + " text-ink-2"} aria-label="顾问模型" aria-haspopup="menu" aria-expanded={!!menu.anchor} disabled={saving} onClick={menu.open}>
      顾问<span className="@[560px]:inline hidden"> · {active ? advisorName(saved) : "关"}</span> ﹀
    </button>
    {menu.anchor && <Menu anchor={menu.anchor} onClose={menu.close} align="right" side="top" items={[
      { key: "off", label: "关闭顾问", checked: !assistant.claude_advisor_enabled, onSelect: () => save("") },
      ...choices.map((id) => ({ key: id, label: advisorName(id), checked: active && saved === id, onSelect: () => save(id) })),
    ]} />}
  </>;
}
