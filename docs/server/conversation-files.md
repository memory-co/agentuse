# 對話文件與消息附件

附件元資料與分頁 DTO 見 [sdk/golang/attachments.go](../../sdk/golang/attachments.go)。上傳、下載及前端型別可從 [DTO 源碼索引](api.md#dto-源码索引) 查找。

每個 conversation 都有獨立的文件樹。點擊對話中的“文件”按鈕，會打開居中的文件管理器彈層；平時不佔用對話空間。桌面端頂部是可點擊的路徑欄，左邊顯示多級文件樹和搜索，右邊可以預覽圖片、UTF-8 文本、ZIP 目錄和 PDF。小屏幕使用同一彈層，以“瀏覽文件／文件預覽”切換列表與內容。

向下滾動時會繼續載入文本。ZIP 可以逐層瀏覽目錄和檔案大小，不解壓內容。PDF 可以翻頁、輸入頁碼跳轉或縮放。無法預覽時可下載原件。詳見[文件預覽接口](api.md#文件预览)。

查看長圖時，可點擊“適應寬度”讓圖片等比填滿預覽區寬度，再上下滾動查看細節。點擊“顯示全圖”可恢復整張圖片預覽。

對話頁的右側留給多線程會話的子會話列表，顯示標題與狀態，點擊即可進入；小屏幕通過“子會話”按鈕打開列表。單線程對話不顯示子會話側欄。

```text
/
├── user_input/
│   ├── 截圖.png
│   └── specs/需求.txt
└── reports/
    └── daily/result.txt
```

用戶上傳的文件進入 `user_input/`。AI 產物使用自己的相對路徑，例如 `reports/daily/result.txt`。相同路徑的重複上傳會生成帶編號的新路徑，保留原文件。不同 conversation 的路徑相互獨立。

## 隨消息發送文件

1. 在消息輸入框點擊回形針按鈕選擇文件，或直接貼上剪貼簿圖片（Ctrl+V / Cmd+V）。圖片會加入本條消息的附件草稿並顯示縮略圖，發送前可以移除，也可以只發圖片或文件；普通文字仍直接貼入輸入框。
2. 點擊發送後，頁面先上傳尚未保存的文件，再提交本條消息選定的附件。
3. 消息下方顯示文件卡片及相對路徑，點擊即可打開文件管理器，自動定位該文件並預覽。下一條消息默認不攜帶之前的附件。
4. 複用已上傳文件時，在文件管理器中選中文件，點擊“添加到消息”。

新會話和後續消息使用相同流程。上傳或發送失敗時保留草稿和已成功上傳的文件，重試會複用這些文件。已經被消息引用的附件會保留到對話刪除時一起清理；未關聯消息的文件可以從文件管理器刪除。點擊“添加到消息”會關閉彈層並返回輸入框；關閉或按 Escape 則回到原先打開文件的按鈕，已有草稿不會丟失。

消息仍記錄本次選定的附件，Client 不提前下載。`agentuse harness context attachment list` 直接查詢整個 conversation 的 Server 附件，`agentuse harness context attachment download PATH` 按 conversation 相對路徑選擇文件，保存到 workspace/<relative_path>；先前或其他 run 的文件同樣可下載。從消息取回當時發送的版本時，使用 `agentuse harness context attachment download --id ID`。

## AI 輸出

AI 使用 `agentuse harness context attachment upload` 上傳產物。在 workspace 內上傳 `reports/result.txt` 時，會保留這個相對路徑；只接受 workspace 內的文件。Server 因重名而分配新路徑時，Client 也保存到相同路徑。`user_input/` 專用於用戶輸入，AI 無法寫入該目錄。

上傳後文件出現在對應 conversation 的文件樹中；run 的最終回覆會附上本次產物的文件卡片。上下文工具說明見 [Client context](../client/context.md)。

## API

上傳仍使用 `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/attachments`，multipart 可提供 `path` 指定相對路徑；用戶路徑始終位於 `user_input/` 下。Attachment 返回 `relative_path` 和 `version`。消息通过附件 ID 固定到该版本。收录到 [资产](../platform/assetService/readme.md) 时，該版本的內容登記為資產的首個版本。

消息通過 `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/messages` 的 `attachment_ids` 選擇文件：

```json
{
  "prompt": "請分析這張圖片",
  "to_agent_ids": ["image-helper"],
  "attachment_ids": ["at_示例"]
}
```

省略或空數組表示本條消息沒有附件。附件必須屬於當前 conversation，最多 64 個；重複 ID 去重。沒有文本時可以只提供附件。Message 的 `attachments` 保存所選文件的元數據快照，最終 AI 回覆同樣記錄該 run 的輸出文件。

升級到資料庫 v2 時，請保留檔案儲存位置並依照[資料庫配置與升級](database.md#结构版本)匯出、匯入。

目錄創建、移動、重命名等後續操作列在 [文件樹設計的 TODO](../../designs/v3/conversation-files.md#todo)。

按路径读写使用 `/apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/files/{path...}`。PUT 追加版本，GET 默认读取当前版本，可传 `?version=N`。DELETE 隐藏路径并保留历史。写入与删除可传 `?expected_version=N`，版本冲突时返回 409。

会话管理文件的访问权限。字节由[文件服务](../platform/fileService/readme.md)在各工作區內按 SHA-256 去重，保存在本地、OSS 或 S3。删除会话后只回收无其他引用的内容。
