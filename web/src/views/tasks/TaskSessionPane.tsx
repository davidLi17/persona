// A task's linked conversation beside its detail, sharing the local task tree and chat.
import { Suspense, type CSSProperties, type ReactNode } from "react";
import { t } from "../../i18n";
import { openFromPage } from "../../lib/handoff";
import { lazyPage } from "../../lib/lazy-page";
import { stateName } from "../../lib/state-labels";
import type { TodoAgent } from "../../lib/todos";
import { IconButton, Loading } from "../../ui/atoms";
import { Icon, type IconName } from "../../ui/icons";
import { TreePaneSplitter } from "../../ui/TreePaneSplitter";
import type { PaneDotState } from "./task-linked-agents";
import {
  commitTaskSessionWidth,
  resetTaskSessionWidth,
  setTaskDetailFolded,
  setTaskSessionFolded,
  setTaskSessionWidth,
  TASKS_DETAIL_MIN,
  TASKS_SESSION_MIN,
  type TaskPaneLayout,
} from "./tasks-session-layout";
import "./tasks-core.css";

/** The detail toggle: folds the detail, or brings it back. When three panes do not fit (the detail folded for room),
 *  bringing it back folds the session pane instead, as one pane of the two is all there is room for. */
export function toggleTaskDetail(panes: TaskPaneLayout): void {
  if (panes.detail) setTaskDetailFolded(true);
  else if (panes.detailAutoFolded) setTaskSessionFolded(true);
  else setTaskDetailFolded(false);
}

/** The detail and session panes right of the tree, with the drag handle between them while both are open. */
export function TaskPanes({ panes, detailId, sessionId, detail, session }: { panes: TaskPaneLayout; detailId: string; sessionId: string; detail: ReactNode; session: ReactNode }) {
  const both = panes.detail && panes.session;
  // The handle reads the detail's width (it sits on the detail's right edge, as the tree's does) while the page keeps
  // the session pane's: a window resized gives or takes room from the detail, the session pane keeps its width.
  const detailWidth = panes.room - panes.sessionWidth;
  return (
    <div className="tasks-panes" data-testid="tasks-panes" data-detail={panes.detail ? "open" : "folded"} data-session={panes.session ? "open" : "folded"}>
      <div id={detailId} className="tasks-panes-detail" hidden={!panes.detail}>
        {detail}
      </div>
      {both && (
        <TreePaneSplitter
          value={detailWidth}
          min={TASKS_DETAIL_MIN}
          max={Math.max(TASKS_DETAIL_MIN, panes.room - TASKS_SESSION_MIN)}
          onResize={(w) => setTaskSessionWidth(panes.room - w)}
          onCommit={(w) => commitTaskSessionWidth(panes.room - w)}
          onReset={resetTaskSessionWidth}
          label={t("tasks-core.session_resize_label")}
          title={t("tasks-core.resize_title")}
          controls={detailId}
          className="tasks-split-splitter"
        />
      )}
      {panes.session && (
        <section
          id={sessionId}
          className="tasks-panes-session"
          data-testid="tasks-session-pane"
          data-full={panes.detail ? "false" : "true"}
          aria-label={t("tasks-core.session_pane_label")}
          style={{ "--tasks-session-w": `${panes.sessionWidth}px` } as CSSProperties}
        >
          {session}
        </section>
      )}
    </div>
  );
}

function PaneToggle({ icon, label, folded, onToggle, testId, dot, controls }: {
  icon: IconName;
  label: string;
  folded: boolean;
  onToggle: () => void;
  testId: string;
  dot?: PaneDotState;
  controls?: string;
}) {
  // the dot's state is said with the label, so a screen reader hears what the dot shows
  const spoken = dot ? `${label} · ${stateName(dot)}` : label;
  return (
    // ui-placement-ok: folds or unfolds a Tasks page pane, beside the pane it folds (#30043)
    <button
      type="button"
      data-testid={testId}
      aria-label={spoken}
      title={spoken}
      aria-pressed={folded}
      aria-controls={controls}
      onClick={onToggle}
      className="inline-flex size-7 shrink-0 items-center justify-center rounded-control text-ink-2 hover:bg-hover tasks-pane-toggle-btn touch-hit"
    >
      <Icon name={icon} size={15} />
      {dot && <span aria-hidden data-testid={`${testId}-dot`} data-state={dot} className="tasks-pane-toggle-dot" />}
    </button>
  );
}

/** At the right end of the detail's header: folds or unfolds the session pane; folded, it carries the Agent's state dot. */
export function TasksSessionToggle({ folded, onToggle, dot, controls }: { folded: boolean; onToggle: () => void; dot?: PaneDotState; controls?: string }) {
  return (
    <PaneToggle
      icon="chat"
      label={t(folded ? "tasks-core.session_pane_show" : "tasks-core.session_pane_hide")}
      folded={folded}
      onToggle={onToggle}
      testId="tasks-toggle-session"
      dot={folded ? dot : undefined}
      controls={controls}
    />
  );
}

/** At the left end of the session pane's header: folds or unfolds the task detail. */
export function TasksDetailToggle({ folded, onToggle, controls }: { folded: boolean; onToggle: () => void; controls?: string }) {
  return (
    <PaneToggle
      icon="file"
      label={t(folded ? "tasks-core.detail_pane_show" : "tasks-core.detail_pane_hide")}
      folded={folded}
      onToggle={onToggle}
      testId="tasks-toggle-detail"
      controls={controls}
    />
  );
}

const ChatView = lazyPage(() => import("../chat/ChatView").then((m) => m.ChatView));

export function TaskSessionPane({ panes, taskTitle, agent, detailId }: {
  panes: TaskPaneLayout;
  taskTitle: string;
  agent: TodoAgent;
  detailId: string;
}) {
  const { machine_id: mid, session_id: sid } = agent;
  const title = agent.title?.trim() || sid;
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-testid="tasks-session-chat" data-agent={mid + "/" + sid}>
      <header className="flex h-14 shrink-0 items-center gap-2 border-b border-line px-3">
        <TasksDetailToggle folded={!panes.detail} onToggle={() => toggleTaskDetail(panes)} controls={detailId} />
        <div className="min-w-0 flex-1">
          {!panes.detail && <div className="truncate text-label text-ink-3">{taskTitle}</div>}
          <h2 className="truncate text-meta font-medium text-ink">{title}</h2>
        </div>
        <IconButton icon="arrowUpRight" label={t("chat-chatview.open_agent_page")} onClick={() => openFromPage({ name: "session", mid, sid })} />
        <IconButton icon="x" label={t("tasks-core.session_pane_hide")} onClick={() => setTaskSessionFolded(true)} />
      </header>
      <Suspense fallback={<Loading />}>
        <ChatView key={mid + "/" + sid} mid={mid} sid={sid} embedded splitPane />
      </Suspense>
    </div>
  );
}
