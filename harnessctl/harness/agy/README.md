# Antigravity CLI（agy）適配器

獨立分發包，使用 harnessctl/3。需要 Linux、Python 3.9+ 和已登入的 Google Antigravity CLI。本機驗證版本為 agy 1.5.13。適配器以 [ACP v1 stdio](https://antigravity.google/docs/cli/acp/) 呼叫 `agy acp`。

```sh
A=/path/to/agy/harnessctl
"$A" models --cwd /path/to/workspace
"$A" usage --cwd /path/to/workspace
"$A" init /tmp/agy-events.jsonl --cwd /path/to/workspace
printf '%s' 'Your prompt' | "$A" send /tmp/agy-events.jsonl
"$A" status /tmp/agy-events.jsonl
"$A" cancel /tmp/agy-events.jsonl
"$A" reply /tmp/agy-events.jsonl REQUEST_ID allow
```

- `usage` 透過 `agy usage --json` 讀取各模型群組的剩餘百分比和重設時間，需要 agy 1.5.22 或更新版本。
- `init` 可綁定 `--model`、`--agents-md` 和可重複指定的 `--skills-dir`。資源以快照保存於事件檔旁。適配器把指令與技能索引附加到 agy 的 session system prompt，模型按需讀取索引指向的 `SKILL.md`。
- 適配器保存原生會話 ID，回收後透過 `session/resume` 恢復。執行中收到的輸入會依序排到後續 run。
- 新建及恢復執行會話時使用 `agy acp --dangerously-skip-permissions`。原生 CLI 會自動批准所有工具權限請求，包括高風險操作，僅適用於可信且已授權的環境。查詢模型時不使用此參數。若 ACP 發出確認請求，`reply` 支援單次 `allow` 或 `deny`。目前未接入 agy 的問答表單。
- 事件以 [EVENT.md](EVENT.md) 和 [event.schema.json](event.schema.json) 為準。文字分段以 log 回報，最終正文與結果寫為 message 和 result。

AgentUse Client 內建此適配器，登記名稱為 `agy`。獨立使用時只須複製本目錄。
