// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { t } from "../../i18n";
import { CommentBar } from "./CommentBar";
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root; let host: HTMLDivElement;
beforeEach(() => {
  host = document.createElement("div"); document.body.append(host); root = createRoot(host);
  Object.defineProperty(window, "innerWidth", { value: 1280, configurable: true });
  window.matchMedia = vi.fn().mockImplementation((query: string) => ({ matches: query === "(any-pointer: fine)", media: query, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
});
afterEach(() => { act(() => root.unmount()); host.remove(); vi.restoreAllMocks(); });
const props = { selectionText: "selected words", onSave: vi.fn(), onCancel: vi.fn(), onQuoteSelection: vi.fn(), onSideQuestion: vi.fn(), onTranslateSelection: vi.fn(async () => "translated"), onAddImages: vi.fn(async () => {}) };
const rows = () => [...document.querySelectorAll('[role="menu"] [role^="menuitem"]')].map(row => row.querySelector(".flex-1")?.textContent);
it("offers local selection actions and hides the floating bar", () => {
  act(() => root.render(<CommentBar {...props} menuAt={{ x: 40, y: 40 }} />));
  expect(rows()).toEqual([t("chat-messageactions.copy"), t("chat-messageactions.quote"), t("chat-comments.translate_selection"), t("side-question.action"), t("chat-comments.add_comment"), t("chat-comments.add_images")]);
  expect(document.querySelector("[data-comment-bar]")?.getAttribute("data-menu-open")).toBe("true");
});
it("keeps only comment actions while a note is being written", () => {
  act(() => root.render(<CommentBar {...props} initialValue="unsaved note" menuAt={{ x: 40, y: 40 }} />));
  expect(rows()).toEqual([t("chat-comments.add_comment"), t("chat-comments.add_images")]);
});
it("has no menu without a place to open it", () => {
  act(() => root.render(<CommentBar {...props} />));
  expect(document.querySelector('[role="menu"]')).toBeNull();
});
