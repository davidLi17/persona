import { join, resolve } from "node:path";
import { readFile, rename, unlink, writeFile } from "node:fs/promises";
import type { WindowState } from "./window-state.js";

/** The state file holds local desktop preferences and the hub's address, never a credential or web storage. */
export class JSONStore {
  private static pendingWrites = new Map<string, Promise<void>>();
  private static writeSequence = 0;
  private readonly key: string;
  constructor(private readonly file: string) {
    const absolute = resolve(file);
    this.key = process.platform === "win32" ? absolute.toLowerCase() : absolute;
  }
  static inUserData(userData: string): JSONStore { return new JSONStore(join(userData, "desktop-state.json")); }

  async read<T>(): Promise<T | undefined> {
    try {
      const value: unknown = JSON.parse(await readFile(this.file, "utf8"));
      return value && typeof value === "object" && !Array.isArray(value) ? value as T : undefined;
    } catch { return undefined; }
  }

  async update(patch: Record<string, unknown>): Promise<void> {
    // Updates read the state written by the preceding operation, not a stale concurrent snapshot.
    // Store instances are lightweight, so coordinate by their shared state path.
    const previousWrite = JSONStore.pendingWrites.get(this.key) ?? Promise.resolve();
    const operation = previousWrite.then(async () => {
      const previous = await this.read<Record<string, unknown>>() ?? {};
      const next = { ...previous, ...patch };
      const temporary = `${this.file}.${process.pid}.${++JSONStore.writeSequence}.tmp`;
      try {
        await writeFile(temporary, `${JSON.stringify(next, null, 2)}\n`, { mode: 0o600 });
        await rename(temporary, this.file);
      } finally {
        // A failed rename must not leave a temporary file that can be mistaken for state.
        await unlink(temporary).catch(() => {});
      }
    });
    const tail = operation.catch(() => {});
    JSONStore.pendingWrites.set(this.key, tail);
    void tail.finally(() => {
      if (JSONStore.pendingWrites.get(this.key) === tail) {
        JSONStore.pendingWrites.delete(this.key);
      }
    });
    return operation;
  }

  async saveWindow(state: WindowState): Promise<void> { await this.update({ window: state }); }
}
