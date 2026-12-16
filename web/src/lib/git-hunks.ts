/** Single-hunk patches for the Git panel. Unsupported diff formats stay read-only. */
export function gitHunkPatches(diff: string, path: string): string[] {
  if (/^(?:new file mode|deleted file mode|old mode|new mode|rename |copy |Binary files|GIT binary patch)/m.test(diff) ||
      (diff.match(/^diff --git /gm)?.length ?? 0) > 1) return [];
  const starts = [...diff.matchAll(/^@@ -\d+(?:,\d+)? \+\d+(?:,\d+)? @@[^\n]*\n/gm)];
  return starts.map((m, i) => `--- a/${path}\n+++ b/${path}\n${diff.slice(m.index, starts[i + 1]?.index)}`.replace(/\n?$/, "\n"));
}

export type GitHunkOp = "stage" | "unstage" | "discard";

/** Missing capability never produces a request, including on an older Mac. */
export function gitHunkBody(supported: boolean, path: string, patch: string, op: GitHunkOp): Record<string, unknown> | null {
  if (!supported || !patch) return null;
  return { paths: [path], patch, unstage: op === "unstage", discard: op === "discard" };
}
