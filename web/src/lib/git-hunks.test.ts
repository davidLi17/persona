import { describe, expect, it } from "vitest";
import { gitHunkBody, gitHunkPatches } from "./git-hunks";

describe("Git hunk requests", () => {
  it("never builds a hunk request for a node without the capability", () => {
    for (const op of ["stage", "unstage", "discard"] as const) {
      expect(gitHunkBody(false, "app.txt", "patch", op)).toBeNull();
    }
  });
  it("extracts only the selected hunk and preserves trailing spaces and no-newline markers", () => {
    const first = "@@ -1 +1 @@\n-old\n+new \n";
    const second = "@@ -20 +20 @@\n-before\n+after\n\\ No newline at end of file\n";
    const patches = gitHunkPatches("diff --git a/a b/a\n--- a/a\n+++ b/a\n" + first + second, "folder/file name.txt");
    expect(patches).toEqual([first, second].map((h) => "--- a/folder/file name.txt\n+++ b/folder/file name.txt\n" + h));
    expect(gitHunkBody(true, "a", patches[1], "discard")).toEqual({ paths: ["a"], patch: patches[1], unstage: false, discard: true });
    expect(gitHunkPatches("new file mode 100644\n" + first, "a")).toEqual([]);
  });
});
