import { describe, expect, it } from "vitest";
import { below, dirName, normalizePath, pathKey, pathWithin, samePath } from "./files";
import { historyGo, parentPath, pathSegments, tildePath, writableHere } from "./files-nav";
import { parentOf, within } from "./file-ops";
import { relativeSegments, treePathKey } from "./files-tree";
import { outermost, within as usageWithin } from "./usage-map";
import { changePath } from "./turn-changes";
import { typedFolder } from "./typed-folder";
import { codePathRef, findPathRefs } from "./path-refs";
import { directoryKey } from "./workspace-directory";
import { resolveRelative } from "./html-preview";
import { parseUserText } from "./turns";

describe("Windows node path identity on any web host", () => {
  it("uses one identity for separators, case and dot components, preserving Unix filenames", () => {
    expect(samePath("c:/Code/App/./src/../", "C:\\code\\app")).toBe(true);
    expect(samePath("//Server/Share/app", "\\\\server\\share\\APP\\")).toBe(true);
    expect(normalizePath("C:\\..\\..\\app")).toBe("C:/app");
    expect(normalizePath("//server/share/../../app")).toBe("//server/share/app");
    expect(pathKey("/tmp/a\\b")).toBe("/tmp/a\\b");
    expect(samePath("/tmp/App", "/tmp/app")).toBe(false);
    expect(samePath("", "")).toBe(false);
    expect(directoryKey("C:\\Code\\App")).toBe(pathKey("c:/code/app/"));
  });
  it("checks whole components, drive/share roots and traversal", () => {
    expect(below("c:/", "C:\\Code\\App")).toEqual(["Code", "App"]);
    expect(below("C:\\CODE", "c:/Code/App")).toEqual(["App"]);
    expect(pathWithin("C:\\code2", "c:/code")).toBe(false);
    expect(pathWithin("D:\\code", "c:/code")).toBe(false);
    expect(pathWithin("C:\\code\\..\\other", "c:/code")).toBe(false);
    expect(pathWithin("//server/other/a", "\\\\server\\share")).toBe(false);
    expect(relativeSegments("C:\\CODE", "c:/Code/App")).toEqual(["App"]);
    expect(treePathKey("C:\\CODE")).toBe(treePathKey("c:/code/"));
  });
  it("browses drives and shares and recognizes home spelling variants", () => {
    expect(pathSegments("c:\\USERS\\me\\Code", "C:/Users/Me").map((p) => p.title)).toEqual(["~", "Code"]);
    expect(pathSegments("C:\\Code").map((p) => p.title)).toEqual(["C:/", "Code"]);
    expect(pathSegments("\\\\Server\\Share\\Code").map((p) => p.title)).toEqual(["//Server/Share", "Code"]);
    expect(parentPath("C:\\")).toBeNull();
    expect(parentPath("\\\\server\\share")).toBeNull();
    expect(dirName("\\\\server\\share\\Code")).toBe("\\\\server\\share");
    expect(tildePath("c:\\users\\ME\\Code", "C:/Users/Me")).toBe("~/Code");
    expect(writableHere("c:\\users\\ME\\Code", "C:/Users/Me")).toBe(true);
    expect(writableHere("c:\\users\\ME\\.persona\\data", "C:/Users/Me")).toBe(false);
    const h = { current: "C:\\Code", back: [], forward: [] };
    expect(historyGo(h, "c:/code/")).toBe(h);
    expect(typedFolder("\\\\server\\share\\co")?.near?.prefix).toBe("co");
  });
  it("shares comparison across moves, usage and transcript changes", () => {
    expect(within("C:/Code", "c:\\CODE\\App")).toBe(true);
    expect(parentOf("C:\\Code\\App")).toBe("C:\\Code");
    expect(usageWithin("c:\\CODE\\App", "C:/Code")).toBe(true);
    expect(outermost([{ path: "C:/Code" }, { path: "c:\\code" }, { path: "C:\\Code\\App" }])).toHaveLength(1);
    expect(changePath("..\\File.ts", "C:\\Code\\App")).toBe("C:/Code/File.ts");
    expect(resolveRelative("\\\\server\\share\\docs", "../../image.png")).toBe("//server/share/image.png");
  });
  it("links Windows paths and line numbers without treating a drive colon as a URL", () => {
    expect(codePathRef("C:\\My Files\\App.ts:12:5")).toMatchObject({ path: "C:\\My Files\\App.ts", line: 12, col: 5 });
    expect(findPathRefs("Open C:\\Code\\App.ts:12 and \\\\server\\share\\doc.md").map((p) => p.path)).toEqual(["C:\\Code\\App.ts", "\\\\server\\share\\doc.md"]);
    expect(findPathRefs("https://example.com/C:/code/file.ts").some((p) => p.path.startsWith("C:"))).toBe(false);
    expect(parseUserText("<attached_images>C:\\Photos\\a.png\nc:/photos/A.png</attached_images>").photos).toEqual(["C:\\Photos\\a.png"]);
  });
});
