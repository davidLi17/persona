// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
vi.hoisted(() => { window.matchMedia ??= ((query: string) => ({ matches: false, media: query, onchange: null, addEventListener() {}, removeEventListener() {} })) as typeof window.matchMedia; });
vi.mock("../../ui/Markdown", () => ({ Markdown: () => null }));
vi.mock("../../lib/managers", () => ({
  useRoster: () => ({ default: "assistant", managers: [{ id: "assistant", name: "Personal" }] }),
  managerOrder: (r: { managers: unknown[] }) => r.managers,
  managerOf: () => null,
}));
vi.mock("../assistant/Persona", () => ({ usePersona: () => ({ name: "Persona" }), PersonaAvatar: () => null }));
vi.mock("./Skills", () => ({ SkillsGroup: () => null }));
vi.mock("../../lib/store", () => ({ useStore: () => [{ id: "server", manager: "assistant", session_steer: true }], refreshAssistant: vi.fn(), onHubEvent: () => () => {} }));
import { initI18n } from "../../i18n";
import { resetManagerChoice, setRosterDefault } from "../../lib/manager-choice";
import { AssistantSettings } from "./AssistantSettings";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root;
let host: HTMLDivElement;
/** What `GET /assistant?view=main-runtime` answers: a report, or a failure (an older hub without the view). */
let execution: (() => Response) | undefined;
const json = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
const flush = async () => { for (let i = 0; i < 8; i++) await act(async () => { await Promise.resolve(); }); };


let assistant: Record<string, unknown>;
let puts: unknown[];

beforeEach(async () => {
  await initI18n("en");
  history.replaceState(null, "", "/settings?tab=persona");
  resetManagerChoice(); setRosterDefault("assistant");
  host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  execution = undefined;
  puts = [];
  assistant = { manager: "assistant", notes: "", machine_id: "server", main: "main-1", main_machine_id: "server", follow_up_mode: "legacy" };
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input).split("/api/v1")[1];
    if (url === "/assistant?view=main-runtime") return execution ? execution() : json({ error: "not found" }, 404);
    if (url === "/assistant" && init?.method === "PUT") {
      const body = JSON.parse(String(init.body));
      puts.push(body);
      assistant = { ...assistant, ...body };
      return json(assistant);
    }
    if (url === "/assistant") return json(assistant);
    if (url === "/assistant/tasks") return json({ tasks: [] });
    if (url === "/assistant/memory?view=cards") return json({ files: [] });
    throw new Error(`Unexpected path: ${url}`);
  }));
});
afterEach(() => { act(() => root.unmount()); host.remove(); vi.unstubAllGlobals(); });
async function render() {
  await act(async () => root.render(<AssistantSettings />));
  await flush();
  const advanced = host.querySelector<HTMLButtonElement>('[data-settings-group="advanced-automation"] button[aria-expanded="false"]');
  if (advanced) { await act(async () => advanced.click()); await flush(); }
}

it("saves a follow-up choice without changing older client preferences", async () => {
  await render();
  const select = host.querySelector<HTMLSelectElement>('[data-testid="composer-follow-up-mode"]')!;
  expect(select.value).toBe("legacy");
  await act(async () => {
    select.value = "steer";
    select.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await flush();
  expect(puts).toEqual([{ follow_up_mode: "steer" }]);
  expect(select.value).toBe("steer");
});
