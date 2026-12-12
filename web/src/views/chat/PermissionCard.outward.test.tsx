// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { initI18n } from "../../i18n";
import type { Interaction } from "../../lib/types";
import { PermissionCard } from "./PermissionCard";

vi.hoisted(() => {
  window.matchMedia ??= ((query: string) => ({
    matches: false, media: query, onchange: null, addEventListener() {}, removeEventListener() {},
    addListener() {}, removeListener() {}, dispatchEvent: () => false,
  })) as typeof window.matchMedia;
});

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let host: HTMLDivElement;
let root: Root;

beforeEach(async () => {
  await initI18n("en");
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});

afterEach(() => {
  act(() => root.unmount());
  host.remove();
});

const draw = async (ix: Interaction) => {
  await act(async () => root.render(<PermissionCard ix={ix} />));
  await act(async () => { await vi.dynamicImportSettled(); });
};

// The outgoing message of one recognized send/reply, drawn on the card's first screen (`message_preview`).
describe("an outward message's preview on its approval card", () => {
  const send: Interaction = {
    id: "ix_send", machine_id: "hub", session_id: "main", kind: "permission", tool_name: "Chat", outward_write: true,
    decision_class: "outward", summary: "Send to Ops room", // i18n-ignore: server-supplied text
    tool_input: { command: "ol POST /conversations/oc_ops/messages '{\"text\":\"…\"}'" },
    gated_command: { risk: "write", references: ["ol"], line_count: 1 },
    message_preview: {
      target_name: "Ops room", target_id: "oc_ops", target_kind: "group", mentions: ["Alex", "Sam"],
      body: "Deploy is done.\n\nPlease verify the dashboards.",
    },
  };
  const preview = () => host.querySelector<HTMLElement>("[data-message-preview]");

  it("shows the target, the @ mentions and the whole text with its line breaks before Details", async () => {
    await draw(send);
    const block = preview()!;
    expect(block).not.toBeNull();
    expect(block.querySelector("[data-message-preview-target]")?.textContent).toContain("Ops room");
    expect(block.querySelector("[data-message-preview-target]")?.getAttribute("data-message-preview-target")).toBe("group");
    expect([...block.querySelectorAll("[data-message-preview-mentions] span")].map((s) => s.textContent)).toContain("@Alex");
    const body = block.querySelector<HTMLElement>("[data-message-preview-body]")!;
    expect(body.textContent).toBe("Deploy is done.\n\nPlease verify the dashboards.");
    expect(body.className).toContain("whitespace-pre-wrap");
    expect(body.className).toContain("max-h-56");
    expect(body.className).toContain("overflow-y-auto");
    expect(block.querySelector("[data-message-preview-truncated]")).toBeNull();
    // The preview precedes command details.
    const toggle = host.querySelector<HTMLElement>("[data-gated-risk]")!;
    expect(block.compareDocumentPosition(toggle) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("names the target id when the chat name is unknown, and omits empty parts", async () => {
    await draw({ ...send, message_preview: { target_id: "oc_ops", body: "hi" } });
    const block = preview()!;
    expect(block.querySelector("[data-message-preview-target]")?.textContent).toContain("oc_ops");
    expect(block.querySelector("[data-message-preview-mentions]")).toBeNull();
    expect(block.querySelector("[data-message-preview-body]")?.textContent).toBe("hi");
    await draw({ ...send, tool_name: "mail_send", gated_command: undefined, tool_input: {},
      context_view: { fallback: "Review", preview_url: "https://example.com/shot.png" },
      message_preview: { target_name: "A <a@example.com>\nBcc: b@example.com", subject: "Weekly notes", body: "First\nSecond" } });
    expect(preview()?.textContent).toContain("A <a@example.com>\nBcc: b@example.com");
    expect(preview()?.textContent).toContain("Weekly notes");
    expect(preview()?.querySelector("[data-message-preview-body]")?.textContent).toBe("First\nSecond");
    expect(host.querySelector('a[href="https://example.com/shot.png"]')).not.toBeNull();
  });

  it("says so, gently, when the body was cut", async () => {
    await draw({ ...send, message_preview: { ...send.message_preview, truncated: true } });
    expect(preview()!.querySelector("[data-message-preview-truncated]")).not.toBeNull();
  });

  it("draws nothing for an empty preview, and the card is as before without the field", async () => {
    await draw({ ...send, message_preview: {} });
    expect(preview()).toBeNull();
    const { message_preview: _omitted, ...plain } = send;
    await draw(plain);
    expect(preview()).toBeNull();
    expect(host.querySelector("[data-gated-risk]")).not.toBeNull();
  });
});
