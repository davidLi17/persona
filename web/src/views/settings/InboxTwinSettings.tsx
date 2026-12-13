import { useId, useState } from "react";
import { t } from "../../i18n";
import { Loading, Switch } from "../../ui/atoms";
import { api } from "../../lib/api";
import { MANAGER_HEADER } from "../../lib/manager-choice";
import type { InboxItem } from "../../lib/inbox";
import { inboxTwinReadOnly, useInboxTwin, type AutoDraft, type DraftRule } from "./inbox-twin";
import { Group, Row, RowFailed } from "./SettingsParts";

export function InboxTwinSettings({ manager }: { manager: string }) {
  const { state, retry, save, readOnly } = useInboxTwin(manager);
  const [pending, setPending] = useState<boolean | null>(null);
  const [saveFailed, setSaveFailed] = useState(false);
  const description = useId();

  const change = async (enabled: boolean) => {
    if (state?.kind !== "ready" || !state.writable || pending !== null) return;
    setPending(enabled);
    setSaveFailed(false);
    try {
      await save(enabled);
    } catch (error) {
      if (inboxTwinReadOnly(error)) readOnly(state.enabled);
      else setSaveFailed(true);
    } finally {
      setPending(null);
    }
  };

  return (
    <>
    <Group footer={<span id={description}>{t("settings-inbox-twin.description")}</span>}>
      <Row anchor="inbox-twin" label={t("settings-inbox-twin.title")} wrapHint
        hint={state?.kind === "ready" && !state.writable ? t("settings-inbox-twin.read_only") : undefined}>
        {!state && <Loading />}
        {state?.kind === "ready" && <Switch label={t("settings-inbox-twin.title")} describedBy={description} on={pending ?? state.enabled} onChange={change}
          disabled={pending !== null || !state.writable} />}
        {state?.kind === "legacy" && <span className="text-ink-2">{t("settings-inbox-twin.legacy")}</span>}
      </Row>
      {state?.kind === "unavailable" && <RowFailed text={t("settings-inbox-twin.load_failed")} retry={t("settings-assistantsettings.retry")} onRetry={retry} />}
      {saveFailed && <p role="alert" className="px-4 py-3 text-label text-red">{t("settings-inbox-twin.save_failed")}</p>}
    </Group>
    {state?.kind === "ready" && state.draft && (
      <AutoDraftSettings key={manager} manager={manager} draft={state.draft} save={save} disabled={!state.writable || pending !== null} />
    )}
    </>
  );
}

type Target = Omit<DraftRule, "mode"> & { name?: string };
const targetKey = (r: Target) => JSON.stringify([r.source, r.tag, r.value]);

function AutoDraftSettings({ manager, draft, disabled, save }: {
  manager: string; draft: AutoDraft; disabled: boolean; save: (value: AutoDraft) => Promise<void>;
}) {
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const [targets, setTargets] = useState<Target[]>();
  const [loadFailed, setLoadFailed] = useState(false);
  const rules = draft.rules ?? [];
  const blocked = disabled || busy;
  const update = async (patch: Partial<AutoDraft>) => {
    setBusy(true);
    setFailed(false);
    try {
      await save({ enabled: draft.enabled, delay_seconds: draft.delay_seconds, rules, ...patch });
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  const load = async () => {
    setBusy(true);
    setLoadFailed(false);
    try {
      const result = await api<{ items?: InboxItem[] }>("/inbox?sources=all", { headers: { [MANAGER_HEADER]: manager } });
      const choices = new Map<string, Target>();
      for (const item of result.items ?? []) {
        if (item.manager && item.manager !== manager) continue;
        for (const { tag, value, name } of item.mutes ?? []) {
          const target = { source: item.source, tag, value, name };
          choices.set(targetKey(target), target);
        }
      }
      setTargets([...choices.values()]);
    } catch {
      setLoadFailed(true);
    } finally {
      setBusy(false);
    }
  };
  const label = (r: Target) => {
    const tag = r.tag === "sender" ? t("settings-inbox-twin.sender") : r.tag === "repo" ? t("settings-inbox-twin.repo") : t("settings-inbox-twin.chat");
    return [tag, r.name || r.value, r.source].join(" · ");
  };
  const available = targets?.filter((r) => !rules.some((other) => targetKey(other) === targetKey(r)));
  return (
    <Group footer={t("settings-inbox-twin.auto_help")}>
      <Row label={t("settings-inbox-twin.auto_title")}>
        <Switch label={t("settings-inbox-twin.auto_title")} disabled={blocked} on={draft.enabled} onChange={(enabled) => update({ enabled })} />
      </Row>
      <Row label={t("settings-inbox-twin.delay")}>
        <input key={String(draft.delay_seconds) + String(failed)} className="w-20 rounded-control bg-inset px-2 py-1 text-right"
          aria-label={t("settings-inbox-twin.delay")} type="number" min={1} max={3600} required disabled={blocked}
          defaultValue={draft.delay_seconds} onKeyDown={(e) => { if (e.key === "Enter") e.currentTarget.blur(); }}
          onBlur={(e) => {
            const el = e.currentTarget;
            if (!el.checkValidity()) el.value = String(draft.delay_seconds);
            else if (el.valueAsNumber !== draft.delay_seconds) void update({ delay_seconds: el.valueAsNumber });
          }} />
      </Row>
      {rules.map((r, i) => {
        const name = label(targets?.find((v) => targetKey(v) === targetKey(r)) ?? r);
        return <Row key={targetKey(r)} label={name} stackOnNarrow>
          <select className="rounded-control bg-inset px-2 py-1" aria-label={name} value={r.mode} disabled={blocked}
            onChange={(e) => {
              const mode = e.target.value;
              if (mode === "auto" || mode === "manual") void update({ rules: rules.map((old, j) => j === i ? { ...old, mode } : old) });
              else void update({ rules: rules.filter((_, j) => j !== i) });
            }}>
            <option value="manual">{t("settings-inbox-twin.manual")}</option>
            <option value="auto">{t("settings-inbox-twin.auto")}</option>
            <option value="remove">{t("settings-inbox-twin.remove")}</option>
          </select>
        </Row>;
      })}
      <div className="px-4 py-3 text-label">
        {!available ? <button className="text-accent" disabled={blocked} onClick={load}>{t("settings-inbox-twin.add")}</button>
          : available.length === 0 ? t("settings-inbox-twin.none") :
          <select className="w-full rounded-control bg-inset px-2 py-1" aria-label={t("settings-inbox-twin.add")} value="" disabled={blocked}
            onChange={(e) => {
              if (!e.target.value) return;
              const { source, tag, value } = available[Number(e.target.value)];
              void update({ rules: [...rules, { source, tag, value, mode: "manual" }] });
            }}>
            <option value="">{t("settings-inbox-twin.add")}</option>
            {available.map((target, i) => <option value={i} key={targetKey(target)}>{label(target)}</option>)}
          </select>}
        {loadFailed && <p className="text-red" role="alert">{t("settings-inbox-twin.load_failed")}</p>}
        {failed && <p className="text-red" role="alert">{t("settings-inbox-twin.save_failed")}</p>}
      </div>
    </Group>
  );
}
