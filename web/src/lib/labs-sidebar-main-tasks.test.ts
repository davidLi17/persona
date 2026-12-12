// @vitest-environment jsdom
// The main chat's task disclosure (#22401) starts on and can be reset in this browser.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { parseDocument, type ConfigurationDocument } from "./configuration/contract";
import { SIDEBAR_MAIN_TASKS_KEY, sidebarMainTasks } from "./labs";
import { sidebarMainTasksLabsSource } from "./labs-sidebar-main-tasks";

const source = sidebarMainTasksLabsSource();
const read = async () => (await source.read()) as ConfigurationDocument;
beforeEach(() => localStorage.clear());
afterEach(() => localStorage.clear());

describe("the main-chat tasks lab", () => {
  it("is a writable toggle document, on by default", async () => {
    const doc = await read();
    expect(parseDocument(doc).writable).toBe(true);
    expect(doc.groups[0].fields[0]).toMatchObject({ id: "main_tasks", kind: "toggle", default: true });
    expect(doc.values).toEqual({ main_tasks: true });
    expect(sidebarMainTasks()).toBe(true);
  });

  it("persists an opt-out, clears it on reset, and notifies subscribers", async () => {
    const changed = vi.fn();
    const stop = source.subscribe!(changed);
    try {
      const doc = await read();
      const off = (await source.update({ schema_version: 1, id: doc.id, revision: doc.revision, changes: { main_tasks: false } })) as ConfigurationDocument;
      expect(off.values).toEqual({ main_tasks: false });
      expect((await read()).values).toEqual({ main_tasks: false });
      expect(localStorage.getItem(SIDEBAR_MAIN_TASKS_KEY)).toBe("0");
      expect(changed).toHaveBeenCalledTimes(1);

      const on = (await source.update({ schema_version: 1, id: off.id, revision: off.revision, reset: ["main_tasks"] })) as ConfigurationDocument;
      expect(on.values).toEqual({ main_tasks: true });
      expect(localStorage.getItem(SIDEBAR_MAIN_TASKS_KEY)).toBeNull();
      expect(changed).toHaveBeenCalledTimes(2);
    } finally {
      stop();
    }
  });
});
