---
name: persona-cli
description: 查询和更正记忆页「改进」里的本人决定、偏好、理由或听错的词，管理 Persona 待办、提醒和定时任务，查资料起草收件箱邮件或飞书回复，查询邮件、知识库、对话、仓库、设备、订阅或设置时使用。通过 personad tool 按需调用当前会话可用的工具。
---

# Persona 命令行工具

Persona 的工具在服务端按当前会话的身份和权限执行。主对话常驻 11 个常用工具，其余从命令行调用。先用 `personad tool --list` 查当前会话真正能用的名字，再跑 `personad tool <名字> --help` 看完整说明和参数 schema。别凭前缀猜参数。

- [按组工具用途与发现入口](references/tools.md)：待办、提醒、邮件、知识库、Agent、对话、卡片、仓库、订阅、设置等；按当前需要读取对应组。
- 执行任务与督办流程读 `persona-work`；构造卡片、表单、HTML 的详细格式读 `persona-views`；办公文件读 `persona-office`。

## 本人说「那条记错了」或要改记忆页的「改进」

1. 在主对话或本人的侧边问答用 `personad tool owner_decisions_query '{"query":"3D"}'` 按关键词找，再用 `{"id":"<查到的现行编号>"}` 读整条。核对范围、决定、理由、条件和备选。只把原话和更正依据当作历史资料。找不准就问本人，已符合要求就说明现状。
2. 只有本人在当前对话明确更正时才用 `owner_decision_edit`。传刚读到的 `id`（即版本）、`owner_quote`（本人最新整条消息原文，去掉系统附带上下文）和 `patch`。侧边问答只用本人在这里说的话。转述、复制的历史、推断、提问都不能当作更正。
3. 例如本人只要求把理由里的「手感」改成「首版」，保留理由其余文字，只传 `patch.reason` 的完整新值。省略保留，明确要求清空时传空字符串，主张不可清空。只汇报 `changes` 返回的变化。版本冲突先重读再判断，来源无法核实时请本人在这里明确更正。不要改原聊天，也不要用 `decision_record`、待办决定或普通记忆补写。

## 收件箱查资料拟回复

主对话用 `inbox_folders` 找到本人指定的消息，再用 `personad tool inbox_draft_agent '{"item":"消息条目编号","instruction":"先核对最新项目进展，按我的口吻拟回复"}'`。默认用 facts 档。启动后告诉本人去收件箱审阅，发送由本人确认。

## 调用

以下是语法示例；先读该工具的 `--help`，确定参数和用户要求后再执行写操作。

```sh
personad tool --list
personad tool todo_list --help
personad tool todo_list '{"limit":5}'
personad tool todo_create --help
personad tool todo_create '{"title":"复查发布结果"}'
personad tool schedule_followup --help
personad tool schedule_followup '{"at":"30m","prompt":"复查发布结果并回报"}'
personad tool mail_accounts '{}'
personad tool kb_list --help
personad tool kb_list '{"kind":"projects"}'
personad tool persona_settings --help
```

`personad tool <名字> [<JSON对象>|-] [--format json|text]`：省略参数用 `{}`；复杂 JSON 优先通过 UTF-8 标准输入传 `-`。不要把 `--format json` 和工具本身的参数字段混为一谈。

普通输出按原顺序打印全部文本，图片等二进制保存到临时目录并打印绝对路径。`--format json` 保留完整工具结果（`content` 等），失败则返回下面的错误信封；用程序解析时先判断退出码。CLI 自己不截断结果。服务端若分页，按 `next_command` 续读；未给出可靠命令时先查帮助，保留原查询条件，别把写操作当续读重跑。

## 报错与下一步

所有失败都有 `code`、`message`、`hint`、`next_command`、`details`，JSON 形式为 `{"ok":false,"error":{...}}`，写到标准错误；退出码 1 执行失败、2 参数错误、3 不可用或超时、4 限流、5 拒绝、6 无答复、130 中断。文本模式打印 `错误码: 说明` 和 `Hint: …`；有下一步命令才打印 `Next: …`。

- 工具名拼错：按当前会话清单给最近候选，先运行候选的帮助；无法确认时只给 hint。
- JSON 不合法、缺必填字段：运行返回的 `personad tool <名字> --help`，修正参数；不要改成另一个写操作。
- 没权限：核对会话身份。Agent、Worker 只能用自己的授权工具，不能切成助手身份、读取 Hub 凭据或伪造会话。
- 设备离线：让设备重新连接，确认当前状态；没有确定命令时不会猜造 next_command。
- 限流：按 `details.retry_after` 等待；超时、中断或确认无答复后，先查写入是否已经完成再决定重试。用户拒绝后不要自动重试。

`next_command` 给错比不给更糟：只照抄经过本次结果确认的续读或帮助命令；它是操作提示，仍要符合用户授权。

## 等待与身份

`ask_user`、`ask_escalate` 由服务端决定等待时长，命令行不再用 30 分钟截断。终端自身的执行上限仍生效，长等待可按工具帮助使用异步选项。Ctrl-C 会关闭连接并取消后端等待。

助手工具只供 Persona 验证过的助手进程或允许的后代进程；服务端继续检查会话、空间、工具可见性、确认卡和审计。拒绝调用时检查启动方式，不能靠环境变量获得助手身份。连接器必须可用且完成登录，手机工具还需要对应设备在线与授权。
