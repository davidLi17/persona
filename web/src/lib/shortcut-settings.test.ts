// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { applyShortcutOverrides, dispatchSidebarKey, getBindings, registerShortcut } from "./shortcuts";
import { isFindShortcut } from "./terminal-search";

const hub = vi.hoisted(() => ({
  read: vi.fn(), owner: "one", manager: "assistant",
  credentials: undefined as (() => void) | undefined,
  events: new Map<string, (msg: Record<string, unknown>) => void>(),
}));
vi.mock("./api", () => ({
  api: (...args: unknown[]) => hub.read(...args),
  credentialOwner: () => hub.owner,
  subscribeCredentialOwner: (f: () => void) => { hub.credentials = f; return () => { hub.credentials = undefined; }; },
}));
vi.mock("./manager-choice", () => ({
  shownManager: () => hub.manager,
  fromShownManager: (msg: Record<string, unknown>) => !msg.manager || msg.manager === hub.manager,
  onManagerChoice: () => () => {},
}));
vi.mock("./store", () => ({
  onHubEvent: (type: string, f: (msg: Record<string, unknown>) => void) => { hub.events.set(type, f); return () => { hub.events.delete(type); }; },
}));
import { getShortcutSettings, refreshShortcutSettings, saveShortcutOverrides, startShortcutSettings } from "./shortcut-settings";

const settings = (overrides = {}) => ({ overrides, swaps: [], can_write: true });
const tick = () => new Promise((resolve) => setTimeout(resolve, 0));
let stop: (() => void) | undefined;
beforeEach(() => {
  hub.owner = "one";
  hub.read.mockReset().mockResolvedValue(settings());
  applyShortcutOverrides({});
});
afterEach(() => { stop?.(); stop = undefined; applyShortcutOverrides({}); });

it("reads the account on startup, ignores browser-only preferences, and keeps untouched defaults", async () => {
  localStorage.setItem("persona.shortcuts", JSON.stringify({ jump: "Mod+O" }));
  hub.read.mockResolvedValue(settings({ "left-sidebar": "Ctrl+B", "right-panel": "Mod+Alt+B" }));
  stop = startShortcutSettings();
  await tick();
  expect(hub.read).toHaveBeenCalledWith("/web/shortcuts?platform=other");
  expect(getBindings()).toMatchObject({ jump: "Mod+K", "left-sidebar": "Mod+B", "right-panel": "Mod+Alt+B" });
  localStorage.removeItem("persona.shortcuts");
});

it("applies a push immediately and discards a read that started before it", async () => {
  let resolve!: (value: ReturnType<typeof settings>) => void;
  hub.read.mockReturnValue(new Promise((r) => { resolve = r; }));
  stop = startShortcutSettings();
  hub.events.get("web_shortcuts")!({ overrides: { "left-sidebar": "Mod+B", "right-panel": "Mod+Alt+B", help: "Mod+Alt+H" } });
  resolve(settings());
  await tick();
  expect(getBindings()).toMatchObject({ "left-sidebar": "Mod+B", help: "Mod+Alt+H" });
});

it("applies settings-page writes from the server response, including the automatic swap", async () => {
  const final = settings({ "left-sidebar": "Mod+B", "right-panel": "Mod+Alt+B" });
  hub.read.mockResolvedValue(final);
  expect(await saveShortcutOverrides({ "left-sidebar": "Ctrl+B" })).toBe(final);
  expect(hub.read).toHaveBeenCalledWith("/web/shortcuts?platform=other", { method: "PUT", json: { overrides: { "left-sidebar": "Ctrl+B" } } });
  expect(getBindings()["right-panel"]).toBe("Mod+Alt+B");
});

it("uses the settings page's save event immediately, without waiting for the socket echo", async () => {
  stop = startShortcutSettings();
  await tick();
  window.dispatchEvent(new CustomEvent("persona:web-shortcuts", { detail: settings({ "left-sidebar": "Mod+B", "right-panel": "Mod+Alt+B" }) }));
  expect(getBindings()["left-sidebar"]).toBe("Mod+B");
  expect(getShortcutSettings().settings?.bindings?.["left-sidebar"]).toBe("Mod+B");
});

it("resets the old account immediately and rejects its outstanding response", async () => {
  stop = startShortcutSettings();
  await tick();
  applyShortcutOverrides({ jump: "Mod+O" });
  let resolve!: (value: ReturnType<typeof settings>) => void;
  hub.read.mockReturnValueOnce(new Promise((r) => { resolve = r; }));
  const old = refreshShortcutSettings();
  hub.owner = "two";
  hub.credentials!();
  expect(getBindings().jump).toBe("Mod+K");
  resolve(settings({ jump: "Mod+O" }));
  await old;
  await tick();
  expect(getBindings().jump).toBe("Mod+K");
});

it("refreshes after reconnect and reports read failure without dropping a known snapshot", async () => {
  stop = startShortcutSettings();
  await tick();
  hub.read.mockResolvedValue(settings({ help: "Mod+Alt+H" }));
  hub.events.get("hello")!({});
  await tick();
  expect(getBindings().help).toBe("Mod+Alt+H");
  hub.read.mockRejectedValue(new Error("offline"));
  await refreshShortcutSettings();
  expect(getShortcutSettings().error).toBeInstanceOf(Error);
  expect(getBindings().help).toBe("Mod+Alt+H");
});

it("consumes a sidebar chord in an editor input before its original action", () => {
  applyShortcutOverrides({ "left-sidebar": "Mod+B", "right-panel": "Mod+Alt+B" });
  const run = vi.fn();
  const off = registerShortcut("left-sidebar", run);
  const input = document.createElement("textarea");
  const e = new KeyboardEvent("keydown", { key: "b", ctrlKey: true, cancelable: true });
  Object.defineProperty(e, "target", { value: input });
  expect(dispatchSidebarKey(e)).toBe(true);
  expect(e.defaultPrevented).toBe(true);
  expect(run).toHaveBeenCalledWith(expect.objectContaining({ focus: "input" }));
  off();
});

it("rebinding or clearing terminal search replaces the default and the read-only alias", () => {
  const event = { type: "keydown", key: "g", ctrlKey: true, metaKey: false, altKey: true, shiftKey: false };
  applyShortcutOverrides({ "terminal-find": "Mod+Alt+G" });
  expect(isFindShortcut(event, { mac: false, driving: true })).toBe(true);
  expect(isFindShortcut({ ...event, key: "f", altKey: false, shiftKey: true }, { mac: false, driving: true })).toBe(false);
  expect(isFindShortcut({ ...event, key: "f", altKey: false }, { mac: false, driving: false })).toBe(false);
  applyShortcutOverrides({ "terminal-find": "" });
  expect(isFindShortcut(event, { mac: false, driving: true })).toBe(false);
});
