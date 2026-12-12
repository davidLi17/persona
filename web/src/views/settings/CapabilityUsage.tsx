import { useEffect, useState } from "react";
import { formatDate, t } from "../../i18n";
import { api, credentialOwner } from "../../lib/api";
import type { Skill } from "../../lib/hub-update";
import { MANAGER_HEADER } from "../../lib/manager-choice";
import { Button, cx, Loading } from "../../ui/atoms";
import { Group, RowFailed, SettingsHint } from "./SettingsParts";

const groups = ["tool", "cli_tool", "mcp_server", "skill"] as const;
type Kind = typeof groups[number];
type Usage = {
  kind: Kind;
  name: string;
  calls_total: number;
  calls_error: number;
  avg_duration_ms: number;
  last_used_at?: string;
};

export function CapabilityUsage({ manager, owner, skills }: { manager: string; owner: string; skills: Skill[] | null }) {
  const [items, setItems] = useState<Usage[]>();
  const [failed, setFailed] = useState(false);
  const [revision, setRevision] = useState(0);
  const [kind, setKind] = useState<Kind>("tool");
  const [query, setQuery] = useState("");
  const refresh = () => setRevision((n) => n + 1);

  useEffect(() => {
    const controller = new AbortController();
    const current = () => !controller.signal.aborted && credentialOwner() === owner;
    setFailed(false);
    void api<{ items: Usage[] }>("/assistant/capabilities/usage", {
      headers: { [MANAGER_HEADER]: manager }, signal: controller.signal, isAuthContextCurrent: current,
    }).then((report) => {
      if (current()) setItems(report.items);
    }).catch(() => {
      if (current()) setFailed(true);
    });
    return () => controller.abort();
  }, [manager, owner, revision]);

  const entries = (items ?? []).filter((item) => item.kind === kind);
  if (kind === "skill") {
    // The shared directory can also contain skills outside the active launcher profile.
    const known = new Set(entries.map((item) => item.name));
    for (const skill of skills ?? []) {
      if (!known.has(skill.name)) entries.push({ kind, name: skill.name, calls_total: 0, calls_error: 0, avg_duration_ms: 0 });
    }
  }
  const term = query.trim().toLowerCase();
  const visible = entries.filter(({ name }) => name.toLowerCase().includes(term));
  return (
    <Group anchor="skills" title={t("settings-skills.title")}
      right={<Button tone="quiet" icon="retry" onClick={refresh}>{t("settings-skills.refresh")}</Button>}
      footer={t("settings-skills.window")}>
      <div className="space-y-2 p-3">
        <div className="grid grid-cols-2 gap-1 sm:grid-cols-4">
          {groups.map((group) => (
            <button key={group} type="button" aria-pressed={kind === group}
              className={cx("touch-hit rounded-lg px-2 py-2 text-[12px] font-medium", kind === group ? "bg-accent/10 text-accent" : "text-ink-2 hover:bg-ink/5")}
              onClick={() => { setKind(group); setQuery(""); }}>
              {t(`settings-skills.group_${group}`)}
            </button>
          ))}
        </div>
        <input type="search" value={query} onChange={(e) => setQuery(e.target.value)}
          className="w-full rounded-lg border border-line bg-transparent px-3 py-2 text-[13px] text-ink"
          aria-label={t("settings-skills.search")} placeholder={t("settings-skills.search")} />
      </div>
      {failed ? <RowFailed text={t("settings-skills.usage_failed")} retry={t("settings-skills.retry")} onRetry={refresh} /> :
        !items ? <div className="p-4"><Loading /></div> :
        !visible.length ? <SettingsHint>{t("settings-skills.no_entries")}</SettingsHint> : (
          <ul className="max-h-[28rem] divide-y divide-line overflow-y-auto" key={kind}>
            {visible.map((item) => (
              <li key={item.name} className="px-4 py-3">
                <div className="break-all text-[13px] font-medium text-ink">{item.name}</div>
                <dl className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-[12px] tabular-nums text-ink-2">
                  <Metric label={t("settings-skills.calls")} value={item.calls_total} />
                  <Metric label={t("settings-skills.errors")} value={item.calls_error} error={item.calls_error > 0} />
                  <Metric label={t("settings-skills.average")} value={item.calls_total ? t("settings-skills.ms", { ms: Math.round(item.avg_duration_ms) }) : "—"} />
                  <Metric label={t("settings-skills.last")} value={item.last_used_at ? formatDate(item.last_used_at, {
                    month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit",
                  }) : "—"} />
                </dl>
              </li>
            ))}
          </ul>
        )}
    </Group>
  );
}

function Metric({ label, value, error }: { label: string; value: string | number; error?: boolean }) {
  return <div className="flex gap-1"><dt className="text-ink-3">{label}</dt><dd className={error ? "text-red" : undefined}>{value}</dd></div>;
}
