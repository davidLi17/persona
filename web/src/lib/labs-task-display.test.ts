// @vitest-environment jsdom
import { expect, it, vi } from "vitest";
import { parseDocument } from "./configuration/contract";
import { api } from "./api";
import { patchAssistant } from "./store";
import { taskDisplayFields, taskDisplayLabsSource } from "./labs-task-display";

vi.mock("./store", () => ({ patchAssistant: vi.fn() }));
vi.mock("./api", () => ({ api: vi.fn() }));
vi.mock("./manager-choice", () => ({ MANAGER_HEADER: "X-Manager", shownManager: () => "main", sameManager: (a: string, b: string) => a === b }));

it.each(taskDisplayFields)("reads, changes and resets %s for the selected assistant", async (field) => {
  const source = taskDisplayLabsSource("main", field);
  const request = vi.mocked(api);
  request.mockResolvedValueOnce({ manager: "main", [field]: true });
  const { doc } = parseDocument(await source.read());
  expect(doc.values[field]).toBe(true);
  expect(doc.groups[0].fields[0]).toMatchObject({ default: true, kind: "toggle" });
  request.mockResolvedValueOnce({ manager: "main", [field]: false });
  const { doc: saved } = parseDocument(await source.update({ ...doc, changes: { [field]: false } }));
  expect(request).toHaveBeenLastCalledWith("/assistant", expect.objectContaining({ method: "PUT", json: { [field]: false }, headers: { "X-Manager": "main" } }));
  expect(patchAssistant).toHaveBeenLastCalledWith({ [field]: false });
  request.mockResolvedValueOnce({ manager: "main", [field]: true });
  expect(parseDocument(await source.update({ ...saved, reset: [field] })).doc.values[field]).toBe(true);
});
