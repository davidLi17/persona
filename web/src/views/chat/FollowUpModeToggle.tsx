import { useState } from "react";
import { t } from "../../i18n";
import { api, errorText } from "../../lib/api";
import { MANAGER_HEADER } from "../../lib/manager-choice";
import { refreshAssistant } from "../../lib/store";
import type { FollowUpMode } from "./follow-up-delivery";

export interface FollowUpChoice {
  manager: string;
  mode: FollowUpMode;
  onSaved?: (mode: FollowUpMode) => void;
  onError: (error: string) => void;
}

export function FollowUpModeToggle({ manager, mode, onSaved, onError, className }: FollowUpChoice & { className?: string }) {
  const [busy, setBusy] = useState(false);
  const save = async (value: FollowUpMode) => {
    setBusy(true);
    try {
      const result = await api<{ manager: string; follow_up_mode: FollowUpMode }>("/assistant", {
        method: "PUT", headers: { [MANAGER_HEADER]: manager }, json: { follow_up_mode: value },
      });
      if (result.manager !== manager || result.follow_up_mode !== value) throw new Error(t("chat-composer.follow_up_unconfirmed"));
      onSaved?.(value);
      await refreshAssistant();
    } catch (e) {
      onError(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <select data-testid="composer-follow-up-mode" aria-label={t("chat-composer.follow_up_mode")}
      title={t("chat-composer.follow_up_hint")} disabled={busy} value={mode}
      className={className ?? "touch-hit h-7 max-w-24 shrink-0 rounded-full border border-line bg-inset px-2 text-label text-ink"}
      onChange={(e) => void save(e.target.value as FollowUpMode)}>
      <option value="legacy">{t("chat-composer.follow_up_legacy")}</option>
      <option value="queue">{t("chat-composer.follow_up_queue")}</option>
      <option value="steer">{t("chat-composer.follow_up_steer")}</option>
    </select>
  );
}
