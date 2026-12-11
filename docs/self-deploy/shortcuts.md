# Account shortcut settings

The setting `web.shortcuts` belongs to the signed-in owner's Hub account. It is stored in the existing PostgreSQL settings table and shared by browsers and the Windows desktop shell. There is no database migration. Local browser preferences are not the source of truth.

## Shared action catalog

`server/internal/assistant/web_shortcuts.json` is the shared action catalog, extracted from `web/src/lib/shortcuts.ts` without changing upstream defaults. Each entry has `id`, `chord`, `scope`, and optional existing presentation/dispatch metadata. `terminal-find` is also configurable; its default is `Mod+Shift+F`, with `macChord: "Mod+F"` on macOS. Frontend implementations should import this JSON instead of maintaining another default catalog.

`Mod` means Control on Windows/Linux and Command on macOS. Stored chords use canonical modifier order: `Mod`, optional `Alt`, optional `Shift`, then the key. Control/Ctrl/Cmd/Command/Meta aliases are accepted and normalized to Mod. Examples: `Ctrl+B` becomes `Mod+B`; `Ctrl+Alt+B` becomes `Mod+Alt+B`. An empty string disables an action. Only differences from platform defaults are stored.

The upstream defaults remain left sidebar `Mod+Alt+B` and right panel `Mod+B`.

## HTTP API

`GET /api/v1/web/shortcuts` returns:

```json
{
  "overrides": {},
  "bindings": {"left-sidebar":"Mod+Alt+B","right-panel":"Mod+B"},
  "defaults": {"left-sidebar":"Mod+Alt+B","right-panel":"Mod+B"},
  "swaps": [],
  "can_write": true
}
```

The example abbreviates `bindings` and `defaults`; real responses contain every action. Add `?platform=mac` when requesting macOS defaults. `overrides` always contains the account's saved differences, not a full copy of defaults. Read-only devices receive `can_write: false` and may read but cannot write.

`PUT /api/v1/web/shortcuts` accepts `{"overrides":{"left-sidebar":"Ctrl+B"}}`. This is an incremental change: omitted actions keep their current bindings. `{"overrides":{"left-sidebar":null}}` restores one action's default, applying the same automatic swap rule. `{"overrides":{}}` restores all defaults. No approval card is shown. Invalid action IDs or invalid chords return HTTP 400; read-only writes return 403; unavailable storage returns 503.

When a requested chord is occupied, the server atomically gives the displaced action the changed action's previous chord, including when either action still uses its default. For multiple requested actions, IDs are processed in sorted order; an action already at the requested value causes no further swap. Responses always contain the final state and a `swaps` array, for example:

```json
{
  "overrides": {"left-sidebar":"Mod+B","right-panel":"Mod+Alt+B"},
  "bindings": {"left-sidebar":"Mod+B","right-panel":"Mod+Alt+B"},
  "defaults": {"left-sidebar":"Mod+Alt+B","right-panel":"Mod+B"},
  "swaps": [{
    "action":"left-sidebar", "with":"right-panel",
    "action_before":"Mod+Alt+B", "action_after":"Mod+B",
    "with_before":"Mod+B", "with_after":"Mod+Alt+B"
  }],
  "can_write": true
}
```

After a successful write the manager broadcasts `{"type":"web_shortcuts","overrides":{...},"swaps":[...]}` through the existing WebSocket event stream. Clients update their runtime bindings, help and button hints from the returned or broadcast account state. A reconnect should read the endpoint again. The settings page should show the actions named in `swaps` as an informational notice. It should not present a second confirmation step.

## AI entry point

`persona_settings` lists `web.shortcuts`. `get` returns the plain saved override object. `set` takes that object as `value` and returns the full HTTP response shape above, including swaps. It applies immediately, without phone confirmation:

```json
{"action":"get","key":"web.shortcuts"}
{"action":"set","key":"web.shortcuts","value":{"left-sidebar":"Ctrl+B"}}
{"action":"set","key":"web.shortcuts","value":{"left-sidebar":null}}
{"action":"set","key":"web.shortcuts","value":{}}
```

An AI can therefore explain the returned swaps accurately. Setting the left sidebar to Ctrl+B automatically moves the right panel to Ctrl+Alt+B; a second identical write for the right panel is a no-op.

## Local build

Use `Build-PersonaLocal.ps1 -RebuildWeb` for frontend changes. It builds the web client and embeds the new assets and build timestamp in `personad`; the server's existing asset timestamp selection then serves this newer embedded copy. The default build path still reuses the running web client. Deployment continues to use only `E:\tools\persona-local\Deploy-Persona.ps1`, including its existing preflight, lock and recovery checks.

On Windows the builder explicitly runs the existing privacy, password-client, TypeScript, Vite client and public-page steps, using `python` instead of the Windows Store `python3` alias. It replaces the embedding directory only after the web build succeeds.

`-WebMode development-update` selects Vite's existing local development-updater mode. This still compiles and validates modules/resources, but does not enforce startup performance budgets; the builder prints a warning and records `web_mode` in the manifest. Ordinary builds default to `production` and retain those checks. On this checkout, the pre-shortcut baseline also exceeds the 488,305 B first-screen limit: en 493,088 B, ja 495,256 B, zh-Hans 493,920 B. The integrated shortcut change is 32 B smaller in each language (493,056 / 495,224 / 493,888 B). The historical excess remains a recorded limitation of the local update.

## Verification

From `server/`, run `go test ./internal/assistant -run '^TestWebShortcuts' -count=1 -timeout 90s` and `go test ./internal/hub -run '^TestWebShortcutsRoutesAreRelayed$' -count=1 -timeout 60s`. Only the shortcut cases run. They cover unchanged defaults, swapping default and custom bindings, restoration, disabling, account persistence across client reads, immediate AI writes without a card, shared UI/tool storage, live change events, validation, read-only access and Hub forwarding.

The deployment build and the final browser/Windows-shell behavior are separate integration checks after the runtime and settings-page branches are merged. A server test pass does not establish those results.
