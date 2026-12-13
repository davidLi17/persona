// @vitest-environment jsdom
import { act } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Todo } from "../../../lib/todos";
import { api, patchAssistant, flush, host, HOUR, iso, kbProjects, render, t, view } from "../testdata/render-todos-v2";

const id = "layout_demo";
const notes = "Review the sample report.\nCheck the headings.\nCheck the links.\nCheck the tables.\nWrite a short summary.";
const todo: Todo = {
  id, title: "Review the sample report", notes, item_type: "task",
  created_at: iso(HOUR), updated_at: iso(0),
  agents: [
    { machine_id: "demo", session_id: "reader", linked_at: iso(HOUR) },
    { machine_id: "demo", session_id: "checker", linked_at: iso(HOUR) },
  ],
  view: view("working", "agent_running", "working"),
};
const sessions = {
  demo: [
    { machine_id: "demo", session_id: "reader", title: "Read report", cwd: "/demo", state: "working",
      state_since: iso(900_000), updated_at: iso(0), last_text: "Reading the first section" },
    { machine_id: "demo", session_id: "checker", title: "Check references", cwd: "/demo", state: "idle", updated_at: iso(0) },
  ],
};

const find = <T extends HTMLElement = HTMLElement>(testId: string) =>
  document.querySelector<T>(`[data-testid="${testId}"]`);
const click = async (el: HTMLElement | null | undefined) => {
  expect(el).toBeTruthy();
  await act(async () => el!.click());
  await flush();
};
const send = async (el: HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement, value: string) => {
  const prototype = Object.getPrototypeOf(el);
  const event = el instanceof HTMLTextAreaElement ? "input" : "change";
  await act(async () => {
    Object.getOwnPropertyDescriptor(prototype, "value")!.set!.call(el, value);
    el.dispatchEvent(new Event(event, { bubbles: true }));
  });
  await flush();
};
const dismiss = async () => {
  await act(async () => window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })));
  await flush();
};
const writes = () => api.mock.calls.flatMap(([path, init]) => {
  const request = init as { method?: string; json?: Record<string, unknown> } | undefined;
  return path === `/todos/${id}` && request?.method === "PATCH" ? [request.json] : [];
});

async function open({ personal = false, todosV2 = true, needsYou = false } = {}) {
  let saved: Todo = personal ? { ...todo, item_type: "personal", agents: [] } : todo;
  api.mockImplementation(async (path, init) => {
    const request = init as { method?: string; json?: Record<string, unknown> } | undefined;
    if (path === "/todos") return { todos: [saved] };
    if (path === `/todos/${id}`) {
      if (request?.method === "PATCH") saved = { ...saved, ...request.json };
      return { todo: saved };
    }
    if (path === "/kb/projects") return { items: kbProjects };
    return {};
  });
  const live = needsYou ? [sessions.demo[0], { ...sessions.demo[1], state: "needs_you" }] : sessions.demo;
  await render({ todos: [saved], sessions: { demo: live }, todosV2, selectedId: id });
  await vi.waitFor(() => expect(find("todo-plan")).toBeTruthy());
  await act(async () => patchAssistant({ todo_detail_layout: true }));
}

afterEach(() => {
  history.replaceState(null, "", "/");
  vi.restoreAllMocks();
});

describe("to-do detail layout experiment", () => {
  it("puts editable due date, reminder, and priority under the title and retains created time", async () => {
    await open({ personal: true, todosV2: false });
    expect(find("todo-property-created")?.textContent).toContain(t("todos.created_at", { time: "" }).trim());
    expect(find("todo-plan")!.compareDocumentPosition(find("todo-detail-notes")!)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    await click(find("todo-property-due"));
    await click(find("todo-plan-due-tomorrow"));
    expect(writes().at(-1)).toEqual({ due_date: "2026-11-25" });
    await dismiss();

    await click(find("todo-property-remind"));
    await send(find<HTMLInputElement>("todo-plan-remind")!, "2026-11-26T10:30");
    expect(writes().at(-1)).toEqual({ remind_at: new Date("2026-11-26T10:30").toISOString() });
    await dismiss();

    await click(find("todo-property-priority"));
    await send(find<HTMLSelectElement>("todo-plan-priority")!, "high");
    expect(writes().at(-1)).toEqual({ priority: "high" });
    expect(find("todo-property-priority")?.textContent).toBe(t("todos.priority_option_high"));
  });

  it("keeps project editing in the menu and shows a chip only for a chosen project", async () => {
    await open();
    expect(find("todo-plan-project")).toBeNull();
    expect(find("todo-property-project")).toBeNull();
    await click(find("todo-detail-more-menu")?.querySelector("button"));
    const project = [...document.querySelectorAll<HTMLElement>('[role="menuitem"]')]
      .find((item) => item.textContent?.trim() === t("todos.project_label"));
    await click(project);
    await send(find<HTMLSelectElement>("todo-plan-project")!, "ops");
    expect(writes().at(-1)).toEqual({ project: "ops" });
    expect(find("todo-property-project")?.textContent).toBe("Operations");
    await send(find<HTMLSelectElement>("todo-plan-project")!, "");
    expect(find("todo-property-project")).toBeNull();
  });

  it("folds duplicate running controls into an Agent list and opens the selected conversation", async () => {
    await open();
    const toggle = find("todo-agent-list-toggle")!;
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    expect(find("todo-agent-open")).toBeNull();
    expect(find("todo-open-active-agent")).toBeNull();
    expect(find("todo-journey-summary")).toBeNull();
    await click(toggle);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    const rows = host.querySelectorAll<HTMLButtonElement>('[data-testid="todo-agent-open"]');
    expect(rows).toHaveLength(2);
    expect(rows[0]!.textContent).toContain("Reading the first section");
    expect(find("todo-agent-elapsed")?.textContent).toBeTruthy();
    expect(rows[1]!.textContent).toContain("Check references");
    await click(rows[1]);
    expect(location.pathname).toBe("/s/demo/checker");
  });

  it("shows an Agent who needs the user even when the list is folded", async () => {
    await open({ needsYou: true });
    expect(find("todo-agent-list-toggle")?.getAttribute("aria-expanded")).toBe("false");
    expect(find("todo-agent-open")?.textContent).toContain("Check references");
    expect(find("todo-current-agents")?.textContent).not.toContain("Read report");
  });

  it("labels task instructions, folds them to four lines, and saves edits", async () => {
    vi.spyOn(HTMLTextAreaElement.prototype, "scrollHeight", "get").mockReturnValue(120);
    const css = window.getComputedStyle;
    vi.spyOn(window, "getComputedStyle").mockImplementation((el) =>
      el instanceof HTMLTextAreaElement ? { lineHeight: "20px" } as CSSStyleDeclaration : css(el));
    await open();
    const field = find<HTMLTextAreaElement>("todo-detail-notes-input")!;
    const toggle = find("todo-detail-notes-toggle")!;
    expect(find("todo-detail-notes")?.querySelector("h3")?.textContent).toBe(t("todos.detail_instructions"));
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    expect(field.style.height).toBe("80px");
    await click(toggle);
    expect(field.style.height).toBe("120px");
    await click(toggle);
    expect(field.style.height).toBe("80px");
    await send(field, "Use the revised sample");
    await act(async () => field.dispatchEvent(new FocusEvent("focusout", { bubbles: true })));
    expect(writes().at(-1)).toEqual({ notes: "Use the revised sample" });
  });
});
