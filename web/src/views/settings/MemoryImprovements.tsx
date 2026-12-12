import { useEffect, useState } from "react";
import { t } from "../../i18n";
import type { api } from "../../lib/api";
import { conversationPage } from "../../lib/conversation-page";
import type { MemoryEntry } from "../../lib/memory";
import { href, onLinkClick, type Route } from "../../lib/router";
import { Button, Loading } from "../../ui/atoms";
import { Tag } from "../assistant/parts";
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

// Only explicit decisions come from this endpoint. Ordinary memory cards can contain inferences.
interface Improvement {
  id: string;
  scope: string;
  quote: string;
  change: string;
  previous?: string;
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

function Decision({ item, nav }: { item: Improvement; nav: Navigation }) {
  const { change, scope, quote, source, previous, conflicts, evidence, status } = item;
  return (
    <article className="space-y-2 text-meta leading-relaxed text-ink [overflow-wrap:anywhere]">
      <h3 className="font-semibold">{change}</h3>
      {scope && <p className="text-ink-2">{scope}</p>}
      <div className="border-l-2 border-line pl-3">
        <h4 className="font-medium">{t("settings-assistantsettings.improvements_quote")}</h4>
        <blockquote className="whitespace-pre-wrap">{quote}</blockquote>
        {source && <RecordLink record={source} nav={nav} />}
      </div>
      {previous && <p className="text-ink-2">{t("settings-assistantsettings.improvements_previous", { previous })}</p>}
      {!!conflicts?.length && <div>
        <h4 className="font-medium">{t("settings-assistantsettings.improvements_conflicts")}</h4>
        {conflicts.map((r, i) => <RecordLink key={i} record={r} nav={nav} />)}
      </div>}
      <div>
        <h4 className="flex flex-wrap items-center gap-2 font-medium">
          {t("settings-assistantsettings.improvements_effect")}
          {status === "applied" ? <Tag tone="green">{t("settings-assistantsettings.improvements_applied")}</Tag>
            : status === "recurred" ? <Tag tone="orange">{t("settings-assistantsettings.improvements_recurred")}</Tag>
            : <Tag>{t("settings-assistantsettings.improvements_pending")}</Tag>}
        </h4>
        {evidence?.map((r, i) => <RecordLink key={i} record={r} nav={nav} />)}
      </div>
    </article>
  );
}

export function MemoryImprovements({ scopedApi, reveal, ...nav }: Navigation & { scopedApi: typeof api; reveal: boolean }) {
  const [open, setOpen] = useState(reveal);
  const [items, setItems] = useState<Improvement[] | "failed" | null>(null);
  const [retry, setRetry] = useState(0);
  useEffect(() => { if (reveal) setOpen(true); }, [reveal]);
  useEffect(() => {
    if (!open) return;
    const ctl = new AbortController();
    setItems(null);
    void scopedApi<{ items: Improvement[] }>("/assistant/memory/improvements", { signal: ctl.signal }).then(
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
            {items.map(item => <div className="py-3 first:pt-0 last:pb-0" key={item.id}><Decision item={item} nav={nav} /></div>)}
          </div>
        )}
      </Disclosure>
    </div>
  );
}
