// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { t } from "../../i18n";
import { LOCAL_SHORTCUTS, SHORTCUTS } from "../../lib/shortcut-catalog";
import type { AccountShortcuts } from "../../lib/shortcut-settings-api";

const { request, shownToast } = vi.hoisted(() => ({ request: vi.fn(), shownToast: vi.fn() }));
vi.mock("../../lib/api", async (original) => ({ ...(await original<typeof import("../../lib/api")>()), api: request }));
vi.mock("../../ui/atoms", async (original) => ({ ...(await original<typeof import("../../ui/atoms")>()), toast: shownToast }));
const { ShortcutSettings } = await import("./ShortcutSettings");
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let host: HTMLDivElement;
let root: Root;
let response: AccountShortcuts;
const defaults = Object.fromEntries([...SHORTCUTS.map((s) => [s.id, s.chord]), ...LOCAL_SHORTCUTS.map((s) => [s.id, s.chord.other])]);
const recorder = (id: string) => host.querySelector<HTMLButtonElement>(`[data-shortcut-record="${id}"]`)!;
const button = (label: string) => [...host.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.getAttribute("aria-label") === label || b.textContent === label)!;
const mount = async () => { await act(async () => root.render(<ShortcutSettings />)); };
const record = async (id: string, key: string, modifiers: KeyboardEventInit = { ctrlKey: true }) => {
  await act(async () => recorder(id).click());
  await act(async () => recorder(id).dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, ...modifiers })));
};

beforeEach(() => {
  response = { overrides: {}, defaults: { ...defaults }, bindings: { ...defaults }, swaps: [], can_write: true };
  request.mockReset().mockImplementation(async () => structuredClone(response));
  shownToast.mockClear();
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});
afterEach(() => { act(() => root.unmount()); host.remove(); });

describe("account shortcut settings", () => {
  it("lists every action, including terminal Find, with account defaults", async () => {
    await mount();
    expect(request).toHaveBeenCalledWith("/web/shortcuts?platform=other");
    expect(host.querySelectorAll("[data-shortcut-record]")).toHaveLength(Object.keys(defaults).length);
    expect(recorder("left-sidebar").textContent).toBe("CtrlAltB");
    expect(recorder("right-panel").textContent).toBe("CtrlB");
    expect(recorder("terminal-find").disabled).toBe(false);
    expect(button(t("settings-shortcutsettings.reset_all")).disabled).toBe(true);
  });

  it("records and saves one incremental account change, then publishes the saved state", async () => {
    await mount();
    response.overrides = { "left-sidebar": "Mod+Alt+L" };
    response.bindings["left-sidebar"] = "Mod+Alt+L";
    const update = vi.fn();
    window.addEventListener("persona:web-shortcuts", update, { once: true });
    await record("left-sidebar", "l", { ctrlKey: true, altKey: true });
    expect(request).toHaveBeenLastCalledWith("/web/shortcuts?platform=other", { method: "PUT", json: { overrides: { "left-sidebar": "Mod+Alt+L" } } });
    expect(recorder("left-sidebar").textContent).toBe("CtrlAltL");
    expect(host.textContent).toContain(t("settings-shortcutsettings.modified"));
    expect(update).toHaveBeenCalledOnce();
    expect((update.mock.calls[0][0] as CustomEvent).detail).toEqual(response);
  });

  it("cancels recording with Escape without saving", async () => {
    await mount();
    await record("left-sidebar", "Escape", {});
    expect(request).toHaveBeenCalledTimes(1);
    expect(recorder("left-sidebar").getAttribute("aria-pressed")).toBe("false");
  });

  it("accepts occupied chords without confirmation and shows the server's swapped action", async () => {
    await mount();
    response.bindings["left-sidebar"] = "Mod+B";
    response.bindings["right-panel"] = "Mod+Alt+B";
    response.overrides = { "left-sidebar": "Mod+B", "right-panel": "Mod+Alt+B" };
    response.swaps = [{ action: "left-sidebar", with: "right-panel", action_before: "Mod+Alt+B", action_after: "Mod+B", with_before: "Mod+B", with_after: "Mod+Alt+B" }];
    await record("left-sidebar", "b");
    expect(request).toHaveBeenCalledTimes(2);
    expect(recorder("left-sidebar").textContent).toBe("CtrlB");
    expect(recorder("right-panel").textContent).toBe("CtrlAltB");
    const text = t("settings-shortcutsettings.swapped", { name: SHORTCUTS.find((s) => s.id === "right-panel")!.label, chord: "Ctrl+Alt+B" });
    expect(host.textContent).toContain(text);
    expect(shownToast).toHaveBeenCalledWith(text, "info");
    expect(host.querySelector('[role="dialog"]')).toBeNull();
  });

  it("resets one item with null and all items with an empty object", async () => {
    response.bindings["left-sidebar"] = "Mod+Alt+L";
    response.bindings["right-panel"] = "Mod+Alt+R";
    await mount();
    response.bindings["left-sidebar"] = defaults["left-sidebar"];
    await act(async () => button(t("settings-shortcutsettings.reset_shortcut", { name: SHORTCUTS.find((s) => s.id === "left-sidebar")!.label })).click());
    expect(request).toHaveBeenLastCalledWith("/web/shortcuts?platform=other", { method: "PUT", json: { overrides: { "left-sidebar": null } } });
    response.bindings = { ...defaults };
    await act(async () => button(t("settings-shortcutsettings.reset_all")).click());
    expect(request).toHaveBeenLastCalledWith("/web/shortcuts?platform=other", { method: "PUT", json: { overrides: {} } });
    expect(button(t("settings-shortcutsettings.reset_all")).disabled).toBe(true);
    expect(host.textContent).not.toContain(t("settings-shortcutsettings.modified"));
  });

  it("keeps the saved chord when a write fails and shows the error", async () => {
    await mount();
    request.mockRejectedValueOnce(new Error("Could not save"));
    await record("left-sidebar", "l", { ctrlKey: true, altKey: true });
    expect(host.querySelector('[role="alert"]')?.textContent).toContain("Could not save");
    expect(recorder("left-sidebar").textContent).toBe("CtrlAltB");
    expect(shownToast).not.toHaveBeenCalled();
  });

  it("disables editing on read-only devices", async () => {
    response.can_write = false;
    await mount();
    expect(recorder("left-sidebar").disabled).toBe(true);
    expect(host.textContent).toContain(t("settings-shortcutsettings.read_only"));
  });
});
