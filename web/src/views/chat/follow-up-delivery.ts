import type { AssistantInfo, Session } from "../../lib/types";
import { activityOf } from "../../lib/format";

export type FollowUpMode = NonNullable<AssistantInfo["follow_up_mode"]>;

export function followUpGuarded(row: Session, waiting: boolean) {
  return waiting || activityOf(row) === "needs_you" || row.status === "blocked" ||
    row.compaction?.state === "running" || Boolean(row.pending_interactions || row.pending_switch || row.bypass_pending);
}

export function followUpSteer(row: Session | undefined, mode: FollowUpMode | undefined, waiting: boolean, reverse: boolean) {
  if (!row || !mode || mode === "legacy") return undefined;
  if (followUpGuarded(row, waiting)) return false;
  if (activityOf(row) !== "working" || row.guest || row.origin === "inbox") return undefined;
  return (mode === "steer") !== reverse;
}
