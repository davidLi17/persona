import { useEffect, useState, type ReactNode } from "react";
import { t } from "../../i18n";
import { credentialOwner, errorText } from "../../lib/api";
import { todoID } from "../../lib/ids-wire";
import { Button, Loading } from "../../ui/atoms";
import { fetchWorkspaceHistory, type WorkspaceHistoryPage, type WorkspaceHistoryStatus } from "./api";
import type { WorkspaceSidebarTask } from "./workspace-tree";

// The caller keys this list by scope, filters and refresh so an old cursor never crosses queries.
export function WorkspaceHistory({
  owner, manager, status, direction, repositories, q, renderRow,
}: {
  owner: string;
  manager?: string;
  status: WorkspaceHistoryStatus;
  direction?: string;
  repositories: readonly string[];
  q: string;
  renderRow: (task: WorkspaceSidebarTask) => ReactNode;
}) {
  const [page, setPage] = useState<WorkspaceHistoryPage>();
  const [request, setRequest] = useState<{ cursor?: string }>({});
  const [error, setError] = useState<unknown>();
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    const ac = new AbortController();
    setLoading(true);
    setError(undefined);
    const load = async () => {
      try {
        const next = await fetchWorkspaceHistory({
          owner, manager, status, direction, repositories, q, cursor: request.cursor, signal: ac.signal,
        });
        if (ac.signal.aborted || credentialOwner() !== owner) return;
        setPage((prev) => {
          if (!request.cursor || !prev) return next;
          const byId = new Map(prev.items.map((item) => [item.id, item]));
          for (const item of next.items) byId.set(item.id, item);
          return { ...next, items: [...byId.values()] };
        });
      } catch (err) {
        if (!ac.signal.aborted && credentialOwner() === owner) setError(err);
      } finally {
        if (!ac.signal.aborted) setLoading(false);
      }
    };
    const timer = q ? window.setTimeout(load, 250) : undefined;
    if (!q) void load();
    return () => {
      window.clearTimeout(timer);
      ac.abort();
    };
  }, [owner, manager, status, direction, repositories, q, request]);

  return (
    <>
      {page && (
        <div className="flex flex-col gap-0.5" role="list">
          {page.items.map((item) => renderRow({
            id: item.id,
            manager,
            title: item.title || t("task-workspace.untitled_task"),
            bucket: status,
            isClosed: true,
            updatedAt: item.updated_at,
            entry: { todo_id: todoID(item.id), parent_title: item.parent_title },
            direction: item.direction_id ? { id: item.direction_id, label: item.direction_label || item.direction_id } : undefined,
            waitReason: "",
            hasPendingDecision: false,
            repos: [],
          }))}
          {page.total_count === 0 && <span className="p-2 text-meta text-ink-3">{t("task-workspace.empty_filtered_title")}</span>}
        </div>
      )}
      {loading ? <Loading /> : error ? (
        <div role="alert" className="p-2 text-meta text-ink-3">
          {errorText(error)}
          <Button size="sm" tone="quiet" icon="retry" onClick={() => setRequest({ ...request })}>
            {t("task-workspace.retry")}
          </Button>
        </div>
      ) : page?.next_cursor && (
        <Button size="sm" tone="quiet" onClick={() => setRequest({ cursor: page.next_cursor })}>
          {t("task-workspace.history_load_more", { count: Math.max(0, page.total_count - page.items.length) })}
        </Button>
      )}
    </>
  );
}
