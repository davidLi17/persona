// One run in a task's history: shared by Routines' run list and TaskEditor's history so Routines keeps TaskEditor
// off its initial chunk until the user opens the editor dialog.
import { t } from "../../i18n";
import { momentLabel, parseTime, runDetail, runPhase, type RunPhase, runStatusWord, type Run } from "../../lib/routines";
import { cx } from "../../ui/atoms";
import { Icon } from "../../ui/icons";

/** One run in a task's history: when, how it went. */
export function RunLine({ run, now, onOpen, showTitle }: { run: Run; now: Date; onOpen?: (sid: string, mid?: string) => void; showTitle?: boolean }) {
  const at = parseTime(run.at);
  const phase = runPhase(run);
  const failed = phase === "failed";
  const origin = !run.session_id && !!run.origin_session_id && !!run.origin_machine_id;
  const sid = origin ? run.origin_session_id : run.session_id;
  const mid = origin ? run.origin_machine_id : run.machine_id;
  const open = sid && onOpen ? () => onOpen(sid, mid) : undefined;
  const body = (
    <>
      <RunMark phase={phase} label={runStatusWord(run)} />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-meta text-ink">{showTitle ? run.title : at ? momentLabel(at, now) : runStatusWord(run)}</span>
        <span className={cx("block truncate text-submeta", failed ? "text-red" : "text-ink-3")}>
          {showTitle && at ? `${String(at.getHours()).padStart(2, "0")}:${String(at.getMinutes()).padStart(2, "0")} · ` : ""}
          {((phase === "succeeded" && !run.quiet) || phase === "legacy" || ((failed || phase === "skipped") && run.error && !run.owner_skipped)) && <>{runStatusWord(run)} · </>}
          {runDetail(run)}
          {origin && <> · {t("assistant-taskeditor.open_source")}</>}
        </span>
      </span>
      {open && <Icon name="chevronRight" size={12} stroke={2} className="shrink-0 text-ink-3" />}
    </>
  );
  return <div>{open ? (
    <button type="button" onClick={open} title={origin ? t("assistant-taskeditor.open_source") : t("assistant-taskeditor.open_run")} className="flex w-full items-center gap-2.5 px-3.5 py-2 text-left transition-colors hover:bg-hover">
      {body}
    </button>
  ) : (
    <div className="flex items-center gap-2.5 px-3.5 py-2">{body}</div>
  )}
    {run.execution && <details className="px-3.5 pb-2 text-submeta text-ink-3">
      <summary className="cursor-pointer">{t("assistant-taskeditor.execution_used")}</summary>
      {run.conversation && <p>{t(`assistant-taskeditor.conversation_${run.conversation}`)}{run.conversation_reason ? ` · ${t("assistant-taskeditor.conversation_changed")}` : ""}</p>}
      <p className="break-all">{[run.execution.agent, run.execution.launcher, run.execution.model || t("settings-modelconfiguration.provider_default"), run.execution.effort, run.execution.machine_id, run.execution.cwd, run.execution.permission_mode].filter(Boolean).join(" · ")}</p>
    </details>}
  </div>;
}

export function RunMark({ phase, label }: { phase: RunPhase; label: string }) {
  if (phase === "skipped") return <span aria-label={label} role="img" className="size-[18px] shrink-0 rounded-full border-[1.5px] border-line-strong" />;
  const success = phase === "succeeded";
  const failed = phase === "failed";
  const icon = success ? "check" : failed ? "x" : phase === "running" ? "activity" : phase === "unconfirmed" ? "info" : "clock";
  return (
    <span aria-label={label} role="img" className={cx("flex size-[18px] shrink-0 items-center justify-center rounded-full",
      success ? "bg-green-tint text-green" : failed ? "bg-field text-red" : phase === "running" ? "bg-field text-accent-ink" : "bg-field text-ink-3")}>
      <Icon name={icon} size={11} stroke={success || failed ? 3 : 2} />
    </span>
  );
}
