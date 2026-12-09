// Paths belong to the reporting node, independent of the browser host.
// Keep this module free of file/Git UI and network dependencies: chat imports it on the first screen.

export function joinPath(dir: string, name: string): string {
  if (!dir) return name;
  return dir.replace(isWindowsPath(dir) ? /[\\/]+$/ : /\/+$/, "") + "/" + name.replace(/^\/+/, "");
}

// A path from a Windows computer: a drive letter or a UNC share, the same test as baseName's in lib/format.ts. Only
// there is a backslash a separator (the node answers such paths with backslashes); in any other path it is a character
// of a name.
const WINDOWS_PATH = /^[A-Za-z]:[\\/]|^\\\\/;

/** A drive-rooted path or a complete UNC share, in either separator spelling. */
export function isWindowsPath(p: string): boolean {
  return /^[A-Za-z]:[\\/]/.test(p) || /^[\\/]{2}[^\\/]+[\\/][^\\/]+/.test(p);
}

/** Canonical identity for paths reported by a node; Unix names remain case sensitive. */
export function pathKey(p: string): string {
  const clean = normalizePath(p);
  return isWindowsPath(p) ? clean.toLowerCase() : clean;
}

export function samePath(a: string, b: string): boolean {
  return Boolean(a && b) && pathKey(a) === pathKey(b);
}

export function pathWithin(p: string, root: string): boolean {
  return below(root, p) !== null;
}

/** `p` without separators at its end, and where its last separator is now (-1: none). */
function lastPart(p: string): { t: string; at: number } {
  if (!WINDOWS_PATH.test(p)) {
    const t = p.replace(/\/+$/, "");
    return { t, at: t.lastIndexOf("/") };
  }
  const t = p.replace(/[\\/]+$/, "");
  return { t, at: Math.max(t.lastIndexOf("/"), t.lastIndexOf("\\")) };
}

/** The folder `p` is in: "/" for a file at the root, a Windows drive's root with its separator (`C:\`), "" for a bare name. */
export function dirName(p: string): string {
  if (isWindowsPath(p)) {
    const clean = normalizePath(p);
    const root = /^[A-Za-z]:\//.test(clean) ? clean.slice(0, 3) : clean.match(/^\/\/[^/]+\/[^/]+/)![0];
    if (clean.length <= root.length) return p.includes("\\") ? root.replaceAll("/", "\\") : root;
  }
  const { t, at } = lastPart(p);
  if (at < 0) return "";
  if (at === 0) return "/";
  const dir = t.slice(0, at);
  return /^[A-Za-z]:$/.test(dir) ? t.slice(0, at + 1) : dir;
}

export function fileName(p: string): string {
  const { t, at } = lastPart(p);
  return t.slice(at + 1) || p;
}

/** The folders of `path` below `root` (["a", "b"] for root/a/b), [] for root itself, null when it is not inside. */
export function below(root: string, path: string): string[] | null {
  if (!root || !path || isWindowsPath(root) !== isWindowsPath(path)) return null;
  const r = pathKey(root).replace(/\/+$/, ""), p = pathKey(path).replace(/\/+$/, "");
  if (p === r) return [];
  if (!p.startsWith(r + "/")) return null;
  const parentParts = normalizePath(root).replace(/\/+$/, "").split("/").length;
  return normalizePath(path).split("/").slice(parentParts).filter(Boolean);
}

/** A path without "." parts, doubled slashes or ".." where it can go up (a file named two ways is one path). */
export function normalizePath(p: string): string {
  if (isWindowsPath(p)) {
    const unc = /^[\\/]{2}/.test(p);
    const parts = p.split(/[\\/]+/).filter(Boolean);
    const root = unc ? 2 : 1;
    const out = parts.slice(0, root);
    for (const part of parts.slice(root)) {
      if (part === ".") continue;
      if (part === "..") { if (out.length > root) out.pop(); }
      else out.push(part);
    }
    return (unc ? "//" : "") + out.join("/") + (!unc && out.length === root ? "/" : "");
  }
  const abs = p.startsWith("/");
  const out: string[] = [];
  for (const part of p.split("/")) {
    if (!part || part === ".") continue;
    if (part === ".." && out.length && out[out.length - 1] !== ".." && out[out.length - 1] !== "~") out.pop();
    else if (part !== ".." || !abs) out.push(part);
  }
  return (abs ? "/" : "") + out.join("/");
}

