# 按组查 Persona 工具

这是基础工具目录；动态连接器和手机功能以 `personad tool --list` 为准。每个工具的参数细节一律先跑 `personad tool <名字> --help`。常驻 11 项不在本表重复。

## Agent 会话

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `agent_archive` | Archive a coding agent's session (from agents_list) when the user asks to archive or tidy up agents: it leaves the Agents list for Archived in the app, nothing is deleted, and agent_unarchive brings it back (never remove a session any other way). | `personad tool agent_archive --help` |
| `agent_autoname` | Rename one coding agent's session with the model when the user explicitly asks for Auto Rename. | `personad tool agent_autoname --help` |
| `agent_autoname_receipt` | Read-only: inspect the current assistant's existing agent_autoname confirmation cards and one coding agent's current naming snapshot. | `personad tool agent_autoname_receipt --help` |
| `agent_interrupt` | Stop what an agent (from agents_list) is doing right now, and optionally redirect it: its current turn is cut off (Esc in its terminal, or its runtime's cancel), the agent and its session stay, and `then` is sent to it at once as the user would type it. | `personad tool agent_interrupt --help` |
| `agent_modes` | Change a running coding Agent's model, effort, or permission mode via `session.modes` (use `agent_switch` to change launcher). | `personad tool agent_modes --help` |
| `agent_start` | Start a development Agent with a directory and first prompt. | `personad tool agent_start --help` |
| `agent_supervise` | 主对话或方向主管可收编无进行中任务的 Agent。leader 需 done_when。改范围用 task_scope，移交用 agent_transfer。 | `personad tool agent_supervise --help` |
| `agent_switch` | Move a running Claude Code agent (from agents_list) to another launcher on its computer and go on with it, in one step: the agent is quit and resumed on that launcher in the same terminal, with the same conversation, and `text` is sent to it there. | `personad tool agent_switch --help` |
| `agent_transfer` | Move an open Agent task to a current direction or main: main moves any; a lead hands off only its own. | `personad tool agent_transfer --help` |
| `agent_unarchive` | Bring an archived coding agent's session back into the Agents list (find it with agents_list and state archived). | `personad tool agent_unarchive --help` |
| `agents_switch` | Move Claude Code agents to another launcher only when the user asks. | `personad tool agents_switch --help` |

## 仓库

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `repositories_list` | Search this assistant's saved names, aliases, paths and purposes to resolve repository identity. | `personad tool repositories_list --help` |
| `repository_add` | Save a repository for this assistant with owner approval. | `personad tool repository_add --help` |
| `repository_get` | Read this assistant's saved reference by id from repositories_list. | `personad tool repository_get --help` |

## 记忆页「改进」和本人决定

| 工具 | 用途 | 查参入口 |
|---|---|---|
| `owner_decisions_query` | 按关键词找现行决定、按编号读取正文和出处。 | `personad tool owner_decisions_query --help` |
| `owner_decision_edit` | 本人在这里明确纠正后，按现行编号只更正指定字段。 | `personad tool owner_decision_edit --help` |

## 任务与督办

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `concern_report` | Report the outcome of one of the user's concerns (a to-do of kind concern, see todo_list kind concern) and close it: main conversation only. | `personad tool concern_report --help` |
| `decision_record` | 向普通决策账本新增结构化选择。要改「改进」请用上面的本人决定工具。 | `personad tool decision_record --help` |
| `decisions_query` | 查普通决策账本和记忆扩展。查「改进」用 `owner_decisions_query`。 | `personad tool decisions_query --help` |
| `direction_name` | Name a direction (a leader conversation, one of assistant.leaders, current or ended): main conversation only. | `personad tool direction_name --help` |
| `leader_progress` | Report your direction's progress to the user's work log: leader conversations only (assistant.leaders). | `personad tool leader_progress --help` |
| `rulebook_read` | Read the owner's managed rulebooks (read-only). | `personad tool rulebook_read --help` |
| `task_decided` | Record the owner's needs_user choice or user_check Pass ("Pass"); main chat/supervisor only. | `personad tool task_decided --help` |
| `task_plan_withdraw` | Take down a plan card this conversation put up (task_plan) while nothing of it has started: its work was done elsewhere, or the user decided not to do it. | `personad tool task_plan_withdraw --help` |
| `task_retry` | Retry a failed task in its kept tab after clearing the blocker, or reopen it in a new tab. | `personad tool task_retry --help` |
| `task_scope` | The supervisor can change title, criteria, modes or estimate. | `personad tool task_scope --help` |
| `task_start_keys` | Answer a failed startup's shell or Agent prompt in its kept terminal tab while no Agent runs there. | `personad tool task_start_keys --help` |
| `task_start_screen` | Read the last 30 lines of a failed startup's kept tab while the start is being remedied. | `personad tool task_start_screen --help` |

## 卡片

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `page` | Draft a reusable dashboard with view, from_view (own live card at the displayed version), or watch alone. | `personad tool page --help` |
| `view_get` | Read a live card of this conversation: id, version, View, times and actions (the user's reply and values, delivery pending/sent/failed; kind html is a persona.reply, its text what the user confirmed; version the one they saw). | `personad tool view_get --help` |
| `view_update` | Replace a live card of this conversation with a whole new View (rules as view_show); no other conversation or agent can. | `personad tool view_update --help` |

## 地点

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `list_places` | The user's saved places (home, the office, …) with their coordinates and reminder radius, as the user set them in Settings › Assistant › Saved Places or as you saved them with save_place. | `personad tool list_places --help` |
| `save_place` | Save a place to the user's saved places, or change the saved place of the same name. | `personad tool save_place --help` |

## 定时

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `cancel_followup` | Cancel a scheduled follow-up or a repeating task by id (from list_followups). | `personad tool cancel_followup --help` |
| `delete_routine` | Delete a scheduled task (routine or follow-up) by id (from list_followups). | `personad tool delete_routine --help` |
| `list_followups` | List every scheduled task (with ids): follow-ups that have not run yet, repeating ones, daily routines. | `personad tool list_followups --help` |
| `routine_run_now` | Run a routine or follow-up once without changing its schedule. 对 AI 说：「把早报现在跑一次」。 | `personad tool routine_run_now --help` |
| `schedule_followup` | Wake yourself later with `prompt`; `new_conversation: true` uses its own chat. | `personad tool schedule_followup --help` |
| `schedule_routine` | Create a routine, or pass `id` from list_followups to edit fields. | `personad tool schedule_routine --help` |
| `schedule_run_quiet` | End this scheduled run as nothing to report (its task's condition for telling the user not met): no push or unread mark; its history keeps the summary. | `personad tool schedule_run_quiet --help` |
| `schedule_state_set` | Stage the recurring task's state note for this scheduled run. | `personad tool schedule_state_set --help` |

## 密钥与技能

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `secret_run` | Run commands on one of the user's computers with a password only the user knows, for sudo or one-off LAN/CLI auth. | `personad tool secret_run --help` |
| `skill_import` | Import a user-requested skill ZIP through Persona's existing Settings importer. | `personad tool skill_import --help` |

## 对话

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `conversation_archive` | Archive a Persona conversation: it leaves the sidebar's list (it is kept, and listed under 已归档), nothing is deleted. | `personad tool conversation_archive --help` |
| `conversation_new` | Open a requested chat. | `personad tool conversation_new --help` |
| `conversation_read` | Read the recent part of another Persona conversation (an id from conversations_list): the user's messages, what was answered, tool calls in short form, cut like agent_read. | `personad tool conversation_read --help` |
| `conversation_rename` | Rename: direction name via main-only direction_name (no date/kind); ordinary kind/topic becomes MMDD \| kind \| topic using its start date. | `personad tool conversation_rename --help` |
| `conversation_send` | Message another conversation; it waits only for the current turn to end, then delivers without waiting for user silence. | `personad tool conversation_send --help` |
| `conversation_tags_set` | Replace a conversation's tags; [] clears them. | `personad tool conversation_tags_set --help` |
| `conversation_unarchive` | Bring an archived Persona conversation back into the sidebar's list (find it with conversations_list and include_archived). | `personad tool conversation_unarchive --help` |
| `side_chats_list` | 列出当前对话或指定 `id` 直接开出的侧边问答，含最后回复开头。用 `conversation_read` 的 `id` 读取返回的 `session_id`。 | `personad tool side_chats_list --help` |
| `conversations_list` | List your Persona conversations, newest activity first: id, title, tags, last activity, main/running state and last-message gist. | `personad tool conversations_list --help` |
| `conversations_switch` | Preview switches. | `personad tool conversations_switch --help` |
| `owner_messages` | What the owner said over a fixed window: their messages in Persona conversations and every reachable computer's Agent sessions, each with `source` and `why`; use it, not transcripts. | `personad tool owner_messages --help` |

## 待办

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `todo_complete` | Mark one of the user's Persona to-dos done, when the user says it is done (or asks you to close it). | `personad tool todo_complete --help` |
| `todo_create` | Record agreed work/reminders; run via task_plan. | `personad tool todo_create --help` |
| `todo_delete` | Delete one of the user's Persona to-dos for good (its notes, links to agents and decisions go with it), only when the user asks for it to be deleted; one that is finished is completed instead (todo_complete). | `personad tool todo_delete --help` |
| `todo_external_run` | Track a to-do's work in another workflow system (todos_v2). | `personad tool todo_external_run --help` |
| `todo_list` | List Persona to-dos (not Feishu tasks): open/failed starts by default, due first. | `personad tool todo_list --help` |
| `todo_merge` | Explicitly merge two open to-dos atomically (todos_v2). | `personad tool todo_merge --help` |
| `todo_reopen` | Open a done Persona to-do again, when the user says it is not done after all. | `personad tool todo_reopen --help` |
| `todo_repositories_get` | Read a to-do's saved repository/issue/PR associations and catalog status. | `personad tool todo_repositories_get --help` |
| `todo_repositories_set` | Replace atomically using revisions from todo_repositories_get/repositories_list. | `personad tool todo_repositories_set --help` |
| `todo_repository_links_add` | Add 1–50 issue/PR URLs. | `personad tool todo_repository_links_add --help` |
| `todo_repository_links_set` | Set saved-source links. | `personad tool todo_repository_links_set --help` |
| `todo_split` | Split an open to-do atomically (todos_v2). | `personad tool todo_split --help` |
| `todo_workspace` | Manage a to-do's backend workspace on explicit request. | `personad tool todo_workspace --help` |

## 收件箱与消息

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `inbox_draft_agent` | 主对话按需查资料起草，交本人审阅。 | `personad tool inbox_draft_agent --help` |
| `inbox_draft` | Legacy inbox_suggest `reply`. | `personad tool inbox_draft --help` |
| `inbox_folders` | List the folders the user's inbox items are filed under: each `/`-separated path (`work/alerts/engine`, every segment a level) with its item count and open count, and whether automatic filing by the triage model is on. | `personad tool inbox_folders --help` |
| `inbox_move` | Move inbox items into a folder, as the user would from the inbox: `items` are their ids (from inbox_folders, or the id of an item handed to this conversation), `folder` a `/`-separated path (`work/alerts/engine`; a new path makes the folder), or `""` to take them out of every folder. | `personad tool inbox_move --help` |
| `inbox_post` | Put this conversation into the user's Inbox as a row that opens it, so a result is not missed behind a quiet unread dot. | `personad tool inbox_post --help` |
| `inbox_replay` | Only on explicit user request, recover 1-10 exact om_ message IDs from one oc_ chat in an RFC3339 window of at most one hour. | `personad tool inbox_replay --help` |
| `inbox_suggest` | Submit the event's recap and one suggestion (replaces any earlier). | `personad tool inbox_suggest --help` |
| `interaction_answer` | Answer a routed card as supervisor/internal reviewer (including routed internal assistant cards; never your own or a non-routed assistant card). | `personad tool interaction_answer --help` |
| `message_send` | Send IM text (not CLI/ask_user). | `personad tool message_send --help` |

## 机器与资源

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `machine_redeploy` | Redeploy by ID or exact name; return the confirmed outcome. | `personad tool machine_redeploy --help` |
| `machines_list` | List computers' status, resources, agents, launcher failures and builds (over 30s stale; nulls have reasons, do not infer/rank). | `personad tool machines_list --help` |
| `resource_status` | 读取共享门禁、排队票号、重复标记和镜像时效。未知或过期不代表运行成功。 | `personad tool resource_status --help` |

## 用户交互

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `ask_escalate` | Give routed cards to the user when only they can decide: forms or secrets, outward messages in their name, spending, deletion, or decisions that are irreversible, visible to others, change a goal or revisit a prior decision. | `personad tool ask_escalate --help` |
| `notify_user` | Send a push notification (tapping opens this chat). | `personad tool notify_user --help` |

## 知识与订阅

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `kb_get` | Read one entity: metadata, summary.md, project tree/timeline, chat recent messages, recording minutes/recap/action state/retained transcript, meeting recordings, or topic points. | `personad tool kb_get --help` |
| `kb_history_plan` | Show or change what a source's history import reads. | `personad tool kb_history_plan --help` |
| `kb_history_resume` | Approve a source's history import plan, as the selection reads it now, and start or resume the import (it also clears a stop). | `personad tool kb_history_resume --help` |
| `kb_history_status` | How the history import is doing, per source: its state (running, resting, paused, stopped, done, waiting for approval or for the search index), whether its plan is approved, chats done / to go / paused / in error / unreadable with messages read and written, calls and messages in the last hour, the last slowdown, pause and stop with their reasons, and the last call. | `personad tool kb_history_status --help` |
| `kb_history_stop` | Stop the history import now: it makes no further call until the user resumes it (the call in flight, if any, finishes; nothing is cancelled). | `personad tool kb_history_stop --help` |
| `kb_list` | List knowledge-base entities of one kind ranked by importance (P0 first), relevance to the user, recency: projects (short = a feature / launch, long = a team mission), chats, people, docs, meetings, events, recordings (the user's phone / watch recordings; newest first, saying which have meeting minutes, which are all-day recordings with a day recap and its state, and which transcripts have expired), topics (knowledge points curated by subject out of the timelines and chats: concepts, decisions with their reasons, practices, pitfalls, facts, open questions; the biggest first). | `personad tool kb_list --help` |
| `kb_search` | Search the knowledge base: summaries and metadata of chats, people, projects, docs, meetings, events, recordings (minutes and retained transcripts), topics (curated knowledge points: how something works, what was decided and why, steps and pitfalls), project timelines, user notes directories (absolute paths) and, with messages=true, the full message archive (newest days first). | `personad tool kb_search --help` |
| `kb_update` | Write settled facts to the KB. | `personad tool kb_update --help` |
| `subscription_dry_run` | Try a recipe once without saving anything: it calls the tool and answers `dry_run` (`ok`, the five `checks` read_only, args, fields, dedup, interval with their errors; `count` items, `maybe_more` when a full page was all new, `items_path` where the items were found, up to 3 sample `items` as the Inbox would show them (title, sender, time, `summary` the row's preview line, and `problems`: the mapped fields that item has no readable value for), the first item's leaf `paths` with examples for writing `fields`, and `warnings`) and `recipe`, the recipe tried with its items_path filled in, to pass to subscription_save. | `personad tool subscription_dry_run --help` |
| `subscription_get` | Read one subscription in full: its whole recipe (mode, tool, args, items_path, fields, kind, group_by) and where it came from, its schedule, destinations, triage rules, fallback tier, state and error, the shape of the last result, its newest runs (newest first: when, how long, trigger, new and total items, `baseline` items recorded without delivering, error) and its newest held items as samples (title, sender, time, thread, link, the body cut to 300 characters). | `personad tool subscription_get --help` |
| `subscription_list` | List the user's source subscriptions: each pulls one connector source's read-only tool on a schedule into the Inbox and / or the knowledge base. | `personad tool subscription_list --help` |
| `subscription_run` | Run a subscription once now, as Pull Now on its page does (also while both destinations are off), and wait for the run: it answers the run (when, how long, new and total items, `baseline` items recorded without delivering, error), the subscription's state after it and up to 5 of the new items. | `personad tool subscription_run --help` |
| `subscription_save` | Create, change or delete a subscription for the user. | `personad tool subscription_save --help` |
| `subscription_sources` | What can be subscribed to, and how a recipe is written. | `personad tool subscription_sources --help` |

## 邮件

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `mail_accounts` | List the mail accounts the user has configured (name, address, provider). | `personad tool mail_accounts --help` |
| `mail_move` | Move mail after one approval. | `personad tool mail_move --help` |
| `mail_read` | Read a full message: headers, text body, up to 30 distinct links from HTML and attachments (id for mail_save_attachment). | `personad tool mail_read --help` |
| `mail_save_attachment` | Save one attachment (up to 25 MB) under attachments/mail on your computer and return its path. | `personad tool mail_save_attachment --help` |
| `mail_search` | Search mail summaries (account_id from mail_accounts; single-account includes uid_validity for mail_move). | `personad tool mail_search --help` |
| `mail_send` | Send email after approval on the phone. | `personad tool mail_send --help` |

## 配置与模型

| 工具 | 一行用途（取自工具说明） | 查参入口 |
|---|---|---|
| `launcher_import` | Preview/import Claude shell aliases. | `personad tool launcher_import --help` |
| `model_probe` | Run bounded real samples through a saved provider; configuration unchanged, secrets hidden. | `personad tool model_probe --help` |
| `model_profile_capture` | With phone approval, save current model fields into a profile. | `personad tool model_profile_capture --help` |
| `model_profile_clear` | With owner approval, delete all saved profiles and rollback history. | `personad tool model_profile_clear --help` |
| `model_profile_deactivate` | With owner approval, turn off the active profile and keep current model settings. | `personad tool model_profile_deactivate --help` |
| `model_profile_get` | Inspect a saved profile. | `personad tool model_profile_get --help` |
| `model_profile_rollback` | Preview and undo the latest switch's model changes. | `personad tool model_profile_rollback --help` |
| `model_profile_switch` | Inspect first. | `personad tool model_profile_switch --help` |
| `model_profiles_list` | List saved profiles, active profile, drift, rollback previews and audit events. | `personad tool model_profiles_list --help` |
| `persona_settings` | Read and change Persona's settings: inbox sorting and task links, 关于我, default launcher, mail accounts, machine Claude Code exclusions and extensions. | `personad tool persona_settings --help` |

## 动态工具

- 手机 `phone_*`：设备上报的查询、日历、提醒等功能。调用示例先跑 `personad tool phone_device_info --help`，名字需先从当前 `--list` 确认。
- GitHub、飞书及其他连接器：按登录状态和当前空间提供。先 `personad tool --list`，再对确切名字跑 `--help`；支持的人类命令保留 `personad tool --cli <连接器> …`。
- 资源、文件、A2A：`resource_*` 管理执行资源，`file_transfer` 传文件，`a2a_*` 在会话间协作；能否调用由当前身份决定。先跑实际工具的帮助，Agent 不借此取得主对话权限。

## 分组调用示例

下列只读示例均需先查对应帮助；它们不代表当前账号已经连接对应数据源。

```sh
personad tool agent_modes --help
personad tool repositories_list '{"limit":5}'
personad tool conversations_list '{}'
personad tool list_followups '{}'
personad tool mail_accounts '{}'
personad tool kb_list '{"kind":"projects"}'
personad tool subscription_list '{}'
personad tool persona_settings '{"action":"get","key":"assistant.cli_tools"}'
```

其余组先读 `view_get --help`、`list_places --help`、`inbox_folders --help`、`machines_list --help`；完整命令都加 `personad tool` 前缀。密钥使用 `secret_run --help`；不要在示例或诊断输出里放凭据。写入的字段值必须来自用户要求及当前实际结果。
