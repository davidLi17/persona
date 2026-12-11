// Account-backed shortcut recording. The server saves the change and swaps occupied chords atomically.
import { useEffect, useState, useSyncExternalStore } from "react";
import { chordParts, chordText, currentPlatform, DIGITS, eventChord, formatChord, holdShortcuts, parseChord } from "../../lib/shortcuts";
import { LOCAL_SHORTCUTS, SCOPE_LABEL, SHORTCUTS, shortcutDef } from "../../lib/shortcut-catalog";
import { credentialOwner, errorText, subscribeCredentialOwner } from "../../lib/api";
import { readShortcutSettings, writeShortcutSettings, type AccountShortcuts } from "../../lib/shortcut-settings-api";
import { t } from "../../i18n";
import { Button, cx, IconButton, Kbd, Loading, toast } from "../../ui/atoms";
import { Group, Row } from "./SettingsParts";
import { composing } from "../../lib/send-history";

export function ShortcutSettings() {
  const owner = useSyncExternalStore(subscribeCredentialOwner, credentialOwner, credentialOwner);
  const [settings, setSettings] = useState<AccountShortcuts | null>(null);
  const [recording, setRecording] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [retry, setRetry] = useState(0);
  const platform = currentPlatform();
  // Older runtimes list the terminal's Find separately. New runtimes include it in the shared catalog.
  const definitions = [
    ...SHORTCUTS,
    ...LOCAL_SHORTCUTS.filter((s) => !SHORTCUTS.some((d) => d.id === s.id)).map((s) => ({ ...s, chord: s.chord[platform], scope: "terminal" })),
  ];
  const scopes = [...new Set(definitions.map((s) => s.scope))];
  const label = (id: string) => definitions.find((s) => s.id === id)?.label ?? id;

  useEffect(() => {
    let active = true;
    setSettings(null);
    setProblem("");
    setNotice("");
    setRecording(null);
    void readShortcutSettings().then((value) => {
      if (active) setSettings(value);
    }).catch((error) => {
      if (active) setProblem(errorText(error));
    });
    return () => { active = false; };
  }, [owner, retry]);

  useEffect(() => (recording ? holdShortcuts() : undefined), [recording]);

  const save = async (overrides: Record<string, string | null>) => {
    setRecording(null);
    setSaving(true);
    setProblem("");
    setNotice("");
    try {
      const saved = await writeShortcutSettings(overrides);
      if (owner !== credentialOwner()) return;
      setSettings(saved);
      const text = saved.swaps.length
        ? saved.swaps.map((swap) => t("settings-shortcutsettings.swapped", {
            name: label(swap.with), chord: formatChord(swap.with_after, platform) || t("settings-shortcutsettings.unset"),
          })).join("；")
        : t("settings-shortcutsettings.saved");
      setNotice(text);
      toast(text, saved.swaps.length ? "info" : "ok");
    } catch (error) {
      if (owner === credentialOwner()) setProblem(errorText(error));
    } finally {
      setSaving(false);
    }
  };

  const onKey = (e: React.KeyboardEvent, id: string) => {
    if (composing(e.nativeEvent) || e.repeat) return;
    if (e.key === "Tab" && !e.ctrlKey && !e.metaKey && !e.altKey) return;
    e.preventDefault();
    e.stopPropagation();
    if (e.key === "Escape") { setRecording(null); return; }
    const pressed = eventChord(e.nativeEvent, platform);
    if (!pressed && ["Control", "Meta", "Alt", "Shift", "AltGraph"].includes(e.key)) return;
    if (!pressed?.mod) {
      setProblem(t(pressed ? "lib-shortcuts.check_mod" : "lib-shortcuts.check_key", { mod: platform === "mac" ? "⌘" : "Ctrl" }));
      return;
    }
    // Preserve the computer selector's 1–9 family when one of its digits is recorded.
    const key = parseChord(shortcutDef(id)?.chord ?? "")?.key === DIGITS && /^[1-9]$/.test(pressed.key) ? DIGITS : pressed.key;
    void save({ [id]: chordText({ ...pressed, key }) });
  };

  const changed = settings && Object.keys(settings.bindings).some((id) => settings.bindings[id] !== settings.defaults[id]);
  const disabled = !settings?.can_write || saving;

  return (
    <>
      <Group title={t("settings-shortcutsettings.title")} footer={t("settings-shortcutsettings.account_hint")}
        right={<Button tone="quiet" disabled={disabled || !changed} onClick={() => void save({})}>{t("settings-shortcutsettings.reset_all")}</Button>}>
        <div className="px-4 py-3 text-meta text-ink-3" aria-live="polite" aria-busy={saving}>
          {!settings && !problem ? <Loading /> : saving ? t("settings-shortcutsettings.saving") : notice || t("settings-shortcutsettings.instructions")}
        </div>
        {settings && !settings.can_write && <p className="px-4 py-2 text-meta text-ink-3">{t("settings-shortcutsettings.read_only")}</p>}
        {problem && <div role="alert" className="flex items-center gap-2 px-4 py-2 text-meta text-red">
          <span className="flex-1">{problem}</span>
          {!settings && <Button tone="quiet" onClick={() => setRetry((n) => n + 1)}>{t("settings-shortcutsettings.retry")}</Button>}
        </div>}
      </Group>
      {scopes.map((scope) => (
        <Group key={scope} title={scope in SCOPE_LABEL ? SCOPE_LABEL[scope as keyof typeof SCOPE_LABEL] : t("settings-shortcutsettings.terminal_title")}>
          {definitions.filter((s) => s.scope === scope).map((s) => {
            const waiting = recording === s.id;
            const chord = settings?.bindings[s.id] ?? s.chord;
            const custom = settings ? chord !== settings.defaults[s.id] : false;
            return (
              <Row key={s.id} anchor={`shortcut-${s.id}`} label={<span className="flex items-center gap-2">
                {s.label}{custom && <span className="text-meta text-accent-ink">{t("settings-shortcutsettings.modified")}</span>}
              </span>} hint={custom ? t("settings-shortcutsettings.default_chord", { chord: formatChord(settings!.defaults[s.id] ?? s.chord, platform) }) : undefined}>
                <IconButton icon="undo" label={t("settings-shortcutsettings.reset_shortcut", { name: s.label })} size={26} iconSize={13}
                  disabled={disabled || !custom} onClick={() => void save({ [s.id]: null })} />
                <button type="button" disabled={disabled} data-shortcut-record={s.id} aria-pressed={waiting}
                  aria-label={waiting ? t("settings-shortcutsettings.recording_label", { name: s.label }) : t("settings-shortcutsettings.chord_label", { name: s.label, chord: formatChord(chord, platform) || t("settings-shortcutsettings.unset") })}
                  onClick={() => { setProblem(""); setRecording(s.id); }}
                  onKeyDown={waiting ? (e) => onKey(e, s.id) : undefined}
                  onBlur={() => waiting && setRecording(null)}
                  className={cx("touch-hit flex min-h-7 min-w-[7.5rem] items-center justify-end gap-1 whitespace-nowrap rounded-control px-1.5 transition-[background-color,box-shadow,opacity] duration-150 disabled:opacity-50",
                    waiting ? "bg-accent-tint text-[12px] text-accent-ink shadow-[inset_0_0_0_1px_var(--accent)]" : "hover:bg-hover")}>
                  {waiting ? t("settings-shortcutsettings.recording") : chord ? chordParts(chord, platform).map((k, i) => <Kbd key={i}>{k}</Kbd>) : <span className="text-meta text-ink-3">{t("settings-shortcutsettings.unset")}</span>}
                </button>
              </Row>
            );
          })}
        </Group>
      ))}
    </>
  );
}
