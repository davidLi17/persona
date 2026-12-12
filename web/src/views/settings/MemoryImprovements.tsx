import { useEffect, useState } from "react";
import { t } from "../../i18n";
import { ApiError, enc, errorText, type api } from "../../lib/api";
import { conversationPage } from "../../lib/conversation-page";
import type { MemoryEntry } from "../../lib/memory";
import { href, onLinkClick, type Route } from "../../lib/router";
import { Button, Loading } from "../../ui/atoms";
import { inputClass, textareaClass } from "../assistant/parts";
import { Disclosure } from "./SettingsParts";

interface Reference {
  kind: "conversation" | "todo" | "memory" | "text";
  label: string;
  excerpt?: string;
  conversation_id?: string;
  item_id?: string;
  machine_id?: string;
  todo_id?: string;
  name?: string;
}

interface Improvement {
  id: string;
  topic?: string;
  choice?: string;
  correction?: string;
  correction_conversation?: string;
  score_pending?: boolean;
  scope: string;
  quote: string;
  change: string;
  previous?: string;
  usage?: "decision" | "ranked" | "stored";
  condition?: string;
  alternative?: string;
  reason?: string;
  review_when?: string;
  score?: number;
  score_reason?: string;
  wiki_status?: string;
  source?: Reference;
  status: "pending" | "applied" | "recurred";
  conflicts?: Reference[];
  evidence?: Reference[];
}

interface Navigation {
  manager: string;
  entries: MemoryEntry[];
  onOpen: (entry: MemoryEntry) => void;
}

function RecordLink({ record, nav }: { record: Reference; nav: Navigation }) {
  const { kind, label, excerpt, conversation_id, machine_id, item_id, todo_id } = record;
  // A transcript item ID is the only valid message anchor. A sequence number alone opens the conversation.
  let route: Route | undefined;
  if (kind === "conversation" && conversation_id) route = conversationPage(conversation_id, machine_id, nav.manager, item_id, !!machine_id);
  if (kind === "todo" && todo_id) route = { name: "todos", id: todo_id, manager: nav.manager };
  const entry = kind === "memory" && nav.entries.find(e => e.file.name === record.name);
  const link = "touch-hit text-left text-accent-ink underline underline-offset-2";
  return (
    <div>
      {route ? <a className={link} href={href(route)} onClick={e => onLinkClick(e, route)}>{label}</a>
        : entry ? <button type="button" className={link} onClick={() => nav.onOpen(entry)}>{label}</button>
        : label}
      {excerpt && excerpt !== label && <blockquote className="whitespace-pre-wrap text-ink-2">{excerpt}</blockquote>}
    </div>
  );
}

const path = "/assistant/memory/improvements";
const fields = ["choice", "reason", "condition", "alternative", "review_when"] as const;
const actionClass = "min-h-10 text-sm!";

function ImprovementEditor({ item, scopedApi, cancel, reload }: {
  item: Improvement;
  scopedApi: typeof api;
  cancel: () => void;
  reload: (savedID?: string) => void;
}) {
  const [draft, setDraft] = useState<Partial<Record<typeof fields[number], string>>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [conflict, setConflict] = useState(false);
  const patch: typeof draft = {};
  for (const field of fields) {
    const value = draft[field]?.trim();
    if (value !== undefined && value !== (item[field] ?? "")) patch[field] = value;
  }
  const changed = Object.keys(patch).length > 0;
  const invalid = patch.choice === "" || Object.values(patch).some(value =>
    /[\r\n]/.test(value) || new TextEncoder().encode(value).length > 768);
  const save = async () => {
    if (!changed || invalid || busy || conflict) return;
    setBusy(true);
    setError("");
    try {
      const saved = await scopedApi<{ id: string }>(`${path}/${enc(item.id)}`, { method: "PATCH", json: patch });
      reload(saved.id);
    } catch (err) {
      if (err instanceof ApiError && (err.status === 409 || err.status === 404)) setConflict(true);
      else setError(errorText(err));
      setBusy(false);
    }
  };
  return (
    <div className="space-y-3">
      {fields.map(field => {
        const value = draft[field] ?? item[field] ?? "";
        const update = (text: string) => setDraft({ ...draft, [field]: text });
        return <label key={field} className="block space-y-1">
          <span className="block font-medium">{t(`settings-assistantsettings.improvements_field_${field}`)}</span>
          {field === "choice" && item.topic === "post_merge_verification" ? (
            <select className={`${inputClass} min-h-11 text-base!`} value={value} disabled={busy} onChange={e => update(e.target.value)}>
              <option value="self_test">{t("settings-assistantsettings.improvements_self_test")}</option>
              <option value="independent">{t("settings-assistantsettings.improvements_independent")}</option>
            </select>
          ) : (
            <textarea className={`${textareaClass} block min-h-11 text-base!`} rows={field === "choice" || value.length > 20 ? 2 : 1}
              value={value} disabled={busy} onChange={e => update(e.target.value)} />
          )}
        </label>;
      })}
      {invalid && <p role="alert" className="text-red">{t("settings-assistantsettings.improvements_invalid")}</p>}
      {error && <p role="alert" className="text-red">{error}</p>}
      {conflict && <p role="alert" className="text-orange">{t("settings-assistantsettings.improvements_changed")}</p>}
      <div className="flex flex-wrap justify-end gap-2">
        {conflict ? <Button className={actionClass} onClick={() => reload()}>{t("settings-assistantsettings.improvements_reload")}</Button> : <>
          <Button className={actionClass} tone="quiet" disabled={busy} onClick={cancel}>{t("common.cancel")}</Button>
          <Button className={actionClass} tone="primary" busy={busy} disabled={!changed || invalid} onClick={save}>{t("common.save")}</Button>
        </>}
      </div>
    </div>
  );
}

function Decision({ item, nav, edit, editor }: {
  item: Improvement;
  nav: Navigation;
  edit?: () => void;
  editor?: React.ReactNode;
}) {
  const { change, scope, quote, source, previous, conflicts, evidence, usage } = item;
  const status = evidence?.some(r => r.kind === "todo" && r.todo_id) ? item.status : "pending";
  return (
    <article className="min-w-0 space-y-2 text-card-title leading-relaxed text-ink [overflow-wrap:anywhere]">
      <div className="flex flex-wrap items-center justify-between gap-2 text-ink-2">
        <div className="flex flex-wrap gap-x-2">
          {usage && <span className="text-accent-ink">{t(`settings-assistantsettings.improvements_${usage}`)}</span>}
          <span>{scope}</span>
        </div>
        {item.choice && edit && <Button className={actionClass} onClick={edit}>{t("settings-assistantsettings.edit")}</Button>}
      </div>
      {editor || <>
        {item.correction && <h4 className="font-medium text-ink-2">{t("settings-assistantsettings.improvements_field_choice")}</h4>}
        <h3 className="font-semibold">{change}</h3>
        {item.reason && <p>{t("settings-assistantsettings.improvements_reason", { reason: item.reason })}</p>}
        {item.condition && <p>{t("settings-assistantsettings.improvements_condition", { condition: item.condition })}</p>}
        {item.alternative && <p>{t("settings-assistantsettings.improvements_alternative", { alternative: item.alternative })}</p>}
        {item.review_when && <p>{t("settings-assistantsettings.improvements_review", { when: item.review_when })}</p>}
      </>}
      {previous && <p className="text-ink-2">{t("settings-assistantsettings.improvements_previous", { previous })}</p>}
      {item.correction && <div className="border-l-2 border-accent pl-3">
        <h4 className="font-medium">{t("settings-assistantsettings.improvements_correction")}</h4>
        <p className="whitespace-pre-wrap">{item.correction}</p>
        {item.correction_conversation && <RecordLink nav={nav} record={{ kind: "conversation",
          conversation_id: item.correction_conversation, label: t("settings-assistantsettings.improvements_open_correction") }} />}
      </div>}
      {(quote || source) && <details className="border-l-2 border-line pl-3 text-ink-2" open={!item.correction}>
        <summary className="cursor-pointer py-1 font-medium">{t("settings-assistantsettings.improvements_quote")}</summary>
        {quote && <blockquote className="whitespace-pre-wrap">{quote}</blockquote>}
        {source && <RecordLink record={source} nav={nav} />}
      </details>}
      {item.score_pending ? <p className="text-ink-2">{t("settings-assistantsettings.improvements_rescoring")}</p>
        : item.score != null && item.score_reason && <p className="text-ink-2">
        {t("settings-assistantsettings.improvements_value", { score: item.score, reason: item.score_reason })}
      </p>}
      {item.wiki_status && <p className="text-ink-2">{item.wiki_status}</p>}
      {!!conflicts?.length && <div>
        <h4 className="font-medium">{t("settings-assistantsettings.improvements_conflicts")}</h4>
        {conflicts.map((r, i) => <RecordLink key={i} record={r} nav={nav} />)}
      </div>}
      {(usage === "decision" || !usage || !!evidence?.length) && <div>
        <h4 className="flex flex-wrap items-center gap-2 font-medium">
          {t("settings-assistantsettings.improvements_effect")}
          <span className={status === "applied" ? "text-green" : status === "recurred" ? "text-orange" : "text-ink-2"}>
            {t(`settings-assistantsettings.improvements_${status}`)}
          </span>
        </h4>
        {evidence?.map((r, i) => <RecordLink key={i} record={r} nav={nav} />)}
      </div>}
    </article>
  );
}

export function MemoryImprovements({ scopedApi, reveal, ...nav }: Navigation & { scopedApi: typeof api; reveal: boolean }) {
  const [open, setOpen] = useState(reveal);
  const [items, setItems] = useState<Improvement[] | "failed" | null>(null);
  const [retry, setRetry] = useState(0);
  const [editing, setEditing] = useState<string | null>(null);
  const [savedID, setSavedID] = useState<string>();
  useEffect(() => { if (reveal) setOpen(true); }, [reveal]);
  useEffect(() => {
    if (!open) return;
    const ctl = new AbortController();
    setEditing(null);
    setItems(null);
    void scopedApi<{ items: Improvement[] }>(path, { signal: ctl.signal, dedupe: false }).then(
      r => { if (!ctl.signal.aborted) setItems(Array.isArray(r?.items) ? r.items : "failed"); },
      () => { if (!ctl.signal.aborted) setItems("failed"); },
    );
    return () => ctl.abort();
  }, [open, retry, scopedApi]);

  return (
    <div className="px-4 py-2" data-settings-row="memory-improvements">
      <Disclosure title={t("settings-assistantsettings.improvements")} open={open} onToggle={() => setOpen(!open)}>
        {items === null ? <Loading /> : items === "failed" ? (
          <div role="alert" className="flex flex-wrap items-center justify-between gap-2 text-meta text-ink">
            {t("settings-assistantsettings.improvements_failed")}
            <Button size="sm" onClick={() => setRetry(n => n + 1)}>{t("settings-assistantsettings.retry")}</Button>
          </div>
        ) : items.length === 0 ? (
          <p className="text-meta text-ink-2">{t("settings-assistantsettings.improvements_empty")}</p>
        ) : (
          <div className="divide-y divide-line">
            {items.map(item => <div className="py-3 first:pt-0 last:pb-0" key={item.id}
              ref={savedID === item.id ? el => {
                if (el) {
                  el.scrollIntoView?.({ block: "nearest" });
                  setSavedID(undefined);
                }
              } : undefined}>
              <Decision item={item} nav={nav} edit={editing ? undefined : () => setEditing(item.id)}
                editor={editing === item.id && <ImprovementEditor item={item} scopedApi={scopedApi}
                  cancel={() => setEditing(null)} reload={id => { setSavedID(id); setRetry(n => n + 1); }} />} />
            </div>)}
          </div>
        )}
      </Disclosure>
    </div>
  );
}
