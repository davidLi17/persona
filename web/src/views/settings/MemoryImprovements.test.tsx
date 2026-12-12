// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { initI18n } from "../../i18n";
import { resetManagerChoice, setRosterDefault } from "../../lib/manager-choice";
import { routeAt } from "../../lib/router";
import { AssistantSettings } from "./AssistantSettings";

vi.hoisted(() => { window.matchMedia ??= ((query: string) => ({ matches: false, media: query, onchange: null, addEventListener() {}, removeEventListener() {} })) as typeof window.matchMedia; });
vi.mock("../../ui/Markdown", () => ({ Markdown: () => null }));
vi.mock("../../lib/managers", () => ({
  useRoster: () => ({ default: "assistant", managers: [{ id: "assistant", name: "Personal" }, { id: "work", name: "Work" }] }),
  managerOrder: (r: { managers: unknown[] }) => r.managers,
  multiManager: () => true,
  currentRoster: () => null,
}));
vi.mock("../assistant/Persona", () => ({ usePersona: () => ({ name: "Persona" }), PersonaAvatar: () => null }));
vi.mock("./Skills", () => ({ SkillsGroup: () => null }));
vi.mock("../../lib/store", () => ({ useStore: () => [], refreshAssistant: vi.fn() }));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement;
let root: Root;
let response: Response;
const requests: string[] = [];
const updates: { path: string; manager: string; body: unknown }[] = [];
let updateStatus: number;
const decision = {
  id: "d1", scope: "项目 Example", quote: "以后开发者自测就够了", change: "自测后不另派验收", previous: "合并后另派验收",
  source: { kind: "conversation", conversation_id: "chat1", item_id: "i12#0", machine_id: "node", label: "侧边问答" },
  conflicts: [{ kind: "todo", todo_id: "todo_123", label: "旧清单", excerpt: "另派验收" }],
  status: "pending", evidence: [],
};
const panel = () => host.querySelector<HTMLElement>('[data-settings-row="memory-improvements"]')!;
const button = (label: string) => [...panel().querySelectorAll("button")].find(b => b.textContent?.trim() === label)!;
const click = (el: HTMLElement) => act(async () => el.click());
const render = async (reveal = true, manager = "assistant") => {
  await act(async () => root.render(<AssistantSettings manager={manager} revealAnchor={reveal ? "memory-improvements" : null} />));
};

beforeEach(async () => {
  await initI18n("zh-Hans");
  history.replaceState(null, "", "/settings?tab=persona");
  resetManagerChoice();
  setRosterDefault("assistant");
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  requests.length = 0;
  updates.length = 0;
  updateStatus = 200;
  response = Response.json({ items: [] });
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input).split("?")[0];
    const manager = new Headers(init?.headers).get("X-Persona-Manager")!;
    if (init?.method === "PATCH" && path.includes("/assistant/memory/improvements/")) {
      updates.push({ path, manager, body: JSON.parse(String(init.body)) });
      return Response.json(updateStatus === 200 ? { id: "v2" } : { error: "changed" }, { status: updateStatus });
    }
    if (path.endsWith("/assistant/memory/improvements")) { requests.push(manager); return response; }
    if (path.endsWith("/assistant")) return Response.json({ manager, memory_dreaming: false });
    if (path.endsWith("/memory")) return Response.json({ files: [{ name: "note.md", content: "未确认的推断" }] });
    return Response.json({ tasks: [] });
  }));
});
afterEach(() => { act(() => root.unmount()); host.remove(); vi.unstubAllGlobals(); });

const editable = {
  ...decision, id: "v1", usage: "decision", choice: decision.change, reason: "旧理由",
  condition: "示例项目", alternative: "有要求时另派验收", review_when: "下次发布",
};
const field = (name: string) => [...panel().querySelectorAll("label")].find(l => l.textContent?.startsWith(name))!.querySelector("textarea")!;
const typeText = (el: HTMLTextAreaElement, text: string) => act(async () => {
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(el, text);
  el.dispatchEvent(new Event("input", { bubbles: true }));
});

it("cancels locally, then saves only the selected reason and reloads the current record with its source", async () => {
  const other = { ...editable, id: "other", choice: "另一项", change: "另一项" };
  response = Response.json({ items: [other, editable] });
  await render(true, "work");
  const edit = () => click(panel().querySelectorAll("article")[1].querySelector("button")!);
  await edit();
  await typeText(field("选择理由"), "取消的内容");
  await click(button("取消"));
  expect(updates).toHaveLength(0);
  await edit();
  expect(field("选择理由").value).toBe("旧理由");
  await typeText(field("选择理由"), "减少等待");
  response = Response.json({ items: [{ ...editable, id: "v2", reason: "减少等待", correction: "本人在改进页面保存",
    score_pending: true, score: 88, score_reason: "过时的评分" }, other] });
  await click(button("保存"));
  expect(updates).toEqual([{ path: expect.stringMatching(/\/assistant\/memory\/improvements\/v1$/), manager: "work", body: { reason: "减少等待" } }]);
  expect(requests).toEqual(["work", "work"]);
  const cards = panel().querySelectorAll("article");
  expect(cards).toHaveLength(2);
  for (const value of [editable.choice, "减少等待", editable.alternative, editable.condition, "本人在改进页面保存", "待重新评估"]) {
    expect(cards[0].textContent).toContain(value);
  }
  expect(cards[0].textContent).not.toContain("过时的评分");
  expect(cards[1].textContent).toContain(other.choice);
  expect(cards[0].querySelector("details")!.open).toBe(false);
  await click(cards[0].querySelector("summary")!);
  expect(cards[0].querySelector("details")!.open).toBe(true);
  expect(cards[0].querySelector("blockquote")!.textContent).toBe(editable.quote);
  expect(routeAt(cards[0].querySelector("a")!.href)).toMatchObject({ sid: "chat1", at: "i12#0", manager: "work" });
});

it("retains a stale draft without retrying and reloads only on request", async () => {
  response = Response.json({ items: [editable] });
  await render();
  await click(button("编辑"));
  await typeText(field("选择理由"), "草稿");
  await typeText(field("适用条件"), "");
  updateStatus = 409;
  await click(button("保存"));
  expect(updates.map(u => u.body)).toEqual([{ reason: "草稿", condition: "" }]);
  expect(field("选择理由").value).toBe("草稿");
  expect(panel().querySelector('[role="alert"]')?.textContent).toContain("未覆盖");
  expect(button("保存")).toBeUndefined();
  expect(requests).toHaveLength(1);
  response = Response.json({ items: [{ ...editable, id: "v3", reason: "另一端的更正",
    correction: "补充说明", correction_conversation: "aside", correction_message_id: "client-id" }] });
  await click(button("读取最新记录"));
  expect(panel().textContent).toContain("另一端的更正");
  expect(routeAt(panel().querySelector("a")!.href)).toMatchObject({ sid: "aside" });
  expect(routeAt(panel().querySelector("a")!.href)).not.toHaveProperty("at");
  expect(updates).toHaveLength(1);
});

it("loads only on opening, independent of dreaming and inferred memory cards", async () => {
  await render(false);
  expect(requests).toEqual([]);
  await click(button("改进"));
  expect(requests).toEqual(["assistant"]);
  expect(panel().textContent).toContain("暂无改进记录");
  expect(panel().textContent).not.toContain("未确认的推断");
  expect(panel().querySelector("a")).toBeNull();
});

it("shows the pending correction, old location and exact message from settings search", async () => {
  response = Response.json({ items: [decision] });
  await render();
  const text = panel().textContent;
  for (const value of [decision.quote, decision.scope, decision.change, decision.previous, "待验证", "旧清单"]) expect(text).toContain(value);
  const [source, conflict] = panel().querySelectorAll("a");
  expect(routeAt(conflict.href)).toEqual({ name: "todos", id: "todo_123", manager: "assistant" });
  await click(source);
  expect(routeAt(location.href)).toMatchObject({ name: "persona", sid: "chat1", mid: "node", at: "i12#0" });
});

it.each([["applied", "已按新决定执行"], ["recurred", "再次出现"]])("opens the actual %s task in its manager", async (status, title) => {
  response = Response.json({ items: [{ ...decision, status, evidence: [
    { kind: "todo", todo_id: "todo_456", label: "任务交付", excerpt: "交付记录原文" },
  ] }] });
  await render(true, "work");
  expect(requests).toEqual(["work"]);
  expect(panel().textContent).toContain(title);
  expect(panel().textContent).toContain("旧清单");
  expect(panel().textContent).toContain("交付记录原文");
  await click(panel().querySelectorAll("a")[2]);
  expect(routeAt(location.href)).toEqual({ name: "todos", id: "todo_456", manager: "work" });
});

it("reuses the existing memory dialog and never treats a sequence or plain text as a link target", async () => {
  response = Response.json({ items: [{ ...decision, source: { ...decision.source, item_id: undefined, seq: 12 }, conflicts: [
    { kind: "memory", name: "note.md", label: "旧记忆" },
    { kind: "memory", name: "missing.md", label: "不存在的记忆" },
    { kind: "text", label: "https://invalid.example/" },
  ] }] });
  await render();
  const links = panel().querySelectorAll("a");
  expect(links).toHaveLength(1);
  expect(routeAt(links[0].href)).not.toHaveProperty("at");
  expect(button("不存在的记忆")).toBeUndefined();
  await click(button("旧记忆"));
  expect(document.querySelector('[role="dialog"]')?.textContent).toContain("未确认的推断");
});

it("clears the previous manager's records on denial and can retry", async () => {
  response = Response.json({ items: [decision] });
  await render();
  expect(panel().textContent).toContain(decision.quote);
  response = Response.json({ error: "denied" }, { status: 403 });
  await render(true, "work");
  expect(panel().textContent).not.toContain(decision.quote);
  expect(panel().textContent).toContain("无法读取改进记录");
  response = Response.json({ items: [] });
  await click(button("重试"));
  expect(panel().textContent).toContain("暂无改进记录");
});

it("separates the owner's change, assistant estimate and wiki result from execution", async () => {
  response = Response.json({ items: [{
    id: "preference", scope: "本人所有项目", usage: "decision", change: "默认用中文回复",
    quote: "以后都用中文吧", previous: "用英文", condition: "日常问答", alternative: "保留英文原名",
    score: 0, score_reason: "要求容易重获，仍按本人决定执行", wiki_status: "Wiki 已同步", status: "applied",
    source: { kind: "conversation", label: "查看原对话", conversation_id: "aside" },
  }, {
    id: "lesson", usage: "ranked", scope: "项目 Example", change: "保留回退方案",
    reason: "复现耗时两天", review_when: "升级后", score: 98, score_reason: "避免再次丢失环境", wiki_status: "Wiki 有冲突",
  }, { id: "volatile", usage: "stored", change: "余额以现查为准", score: 0, score_reason: "容易过时" }] });
  await render();
  const [choice, lesson, volatile] = panel().querySelectorAll("article");
  for (const text of ["本人决定", "默认用中文回复", "以后都用中文吧", "用英文", "日常问答", "保留英文原名", "助手推断", "0/100", "容易重获", "Wiki 已同步", "待验证"]) {
    expect(choice.textContent).toContain(text);
  }
  expect(routeAt(choice.querySelector("a")!.href)).toMatchObject({ sid: "aside" });
  expect(panel().textContent).not.toContain("已按新决定执行");
  for (const text of ["按价值选取", "复现耗时两天", "升级后", "98/100", "Wiki 有冲突"]) expect(lesson.textContent).toContain(text);
  expect(lesson.textContent).not.toContain("待验证");
  expect(volatile.textContent).toContain("不自动带入");
});
