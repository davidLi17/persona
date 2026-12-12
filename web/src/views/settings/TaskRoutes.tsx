import { useState } from "react";
import { t } from "../../i18n";
import { errorText } from "../../lib/api";
import { Button, toast } from "../../ui/atoms";
import { Group, settingsInputClass } from "./SettingsParts";

export type TaskRoute = Partial<Record<
  "project" | "direction" | "work_role" | "machine" | "pool" | "launcher" | "model" | "tier" | "effort" | "speed", string
>>;

const label = (key: string) => t("settings-assistantsettings.route_" + key);
const roles = ["research", "code", "review"];
const effort = ["minimal", "low", "medium", "high", "xhigh", "max", "ultra"];

export function TaskRoutes({ value, machines, save }: {
  value: TaskRoute[];
  machines: readonly { id: string; name?: string }[];
  save: (routes: TaskRoute[]) => Promise<void>;
}) {
  const [draft, setDraft] = useState<TaskRoute[] | null>(null);
  const [busy, setBusy] = useState(false);
  const rows = draft ?? value;
  async function submit() {
    setBusy(true);
    try {
      await save(rows);
      setDraft(null);
      toast(label("saved"));
    } catch (e) {
      toast(errorText(e), "error");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Group anchor="task-routes" title={label("title")} footer={label("hint")}>
      {rows.map((row, i) => {
        const set = (field: keyof TaskRoute, text: string) =>
          setDraft(rows.map((r, n) => n === i ? { ...r, [field]: text || undefined } : r));
        function field(key: keyof TaskRoute, options?: string[]) {
          const current = row[key] ?? "";
          return (
            <label className="flex min-w-0 flex-col gap-1 text-meta text-ink-2">
              {label(key)}
              {options ? (
                <select className={settingsInputClass} value={current} onChange={e => set(key, e.target.value)}>
                  <option value="">{label(key === "work_role" ? "any" : "inherit")}</option>
                  {current && !options.includes(current) && <option value={current}>{current}</option>}
                  {options.map(v => (
                    <option key={v} value={v}>
                      {key === "work_role" ? label(v) : key === "machine" ? machines.find(m => m.id === v)?.name || v : v}
                    </option>
                  ))}
                </select>
              ) : (
                <input className={settingsInputClass} value={current} onChange={e => set(key, e.target.value)}
                  placeholder={label(key === "project" || key === "direction" ? "any" : "inherit")} />
              )}
            </label>
          );
        }
        return (
          <fieldset key={i} disabled={busy} className="min-w-0 space-y-3 p-3">
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
              {field("project")}{field("work_role", roles)}{field("machine", machines.map(m => m.id))}
              {field("model")}{field("effort", effort)}{field("tier")}
            </div>
            <details open={!!(row.direction || row.pool || row.launcher || row.speed)}>
              <summary className="cursor-pointer text-meta text-ink-2">{label("more")}</summary>
              <div className="mt-2 grid grid-cols-2 gap-3">
                {field("direction")}{field("pool")}{field("launcher")}{field("speed", ["standard", "fast", "ultrafast"])}
              </div>
            </details>
            <Button size="sm" tone="secondary" onClick={() => setDraft(rows.filter((_, n) => n !== i))}>
              {t("settings-assistantsettings.delete")}
            </Button>
          </fieldset>
        );
      })}
      <div className="flex flex-wrap items-center gap-2 p-3">
        <Button tone="secondary" disabled={busy} onClick={() => setDraft([...rows, {}])}>{label("add")}</Button>
        {draft && <>
          <Button busy={busy} onClick={() => void submit()}>{label("save")}</Button>
          <Button tone="secondary" disabled={busy} onClick={() => setDraft(null)}>{label("cancel")}</Button>
        </>}
      </div>
    </Group>
  );
}
