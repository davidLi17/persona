import { useState } from "react";
import { t } from "../../i18n";
import { errorText } from "../../lib/api";
import { setExtensionWebUI, type ExtensionWebUIAccess } from "../../lib/extensions";
import type { ScopedAssistantClient } from "../../lib/scoped-assistant-api";
import { toast } from "../../ui/atoms";
import { Group, Row, Switch } from "./SettingsParts";

const keys = ["side_panel", "file_picker", "chunk_upload"] as const;

export function ExtensionWebUISettings({ id, value, client, disabled, onChanged }: {
  id: string; value: ExtensionWebUIAccess; client: ScopedAssistantClient;
  disabled: boolean; onChanged: () => unknown;
}) {
  const [saving, setSaving] = useState(false);
  const save = async (key: typeof keys[number], on: boolean) => {
    if (saving || disabled) return;
    setSaving(true);
    try {
      await setExtensionWebUI(id, { ...value, [key]: on }, client);
      await onChanged();
    } catch (e) {
      toast(errorText(e), "error");
    } finally {
      setSaving(false);
    }
  };
  return <Group title={t("settings-extensions.local_web_ui")} footer={t("settings-extensions.local_web_upload_hint")}>
    {keys.map((key) => <Row key={key} label={t(`settings-extensions.local_web_${key}`)}>
      <Switch label={t(`settings-extensions.local_web_${key}`)} on={value[key]} disabled={disabled || saving}
        onChange={(on) => void save(key, on)} />
    </Row>)}
  </Group>;
}
