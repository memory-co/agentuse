# Client endpointService：啓動時固定的輸入來源

同一个 Server URL 下按 Workspace 分别登记 endpoint 的提案见 [Workspace 设计草案](server-workspace.md#一台-client-接入多个-workspace)。

> Ed25519 私钥导入与认证及默认开启的 WS 内层加密已实现，见[安全通道与执行期授权](client-server-security.md)。

endpointService 管理 profiles/*.yaml，向 client 提供已註冊來源的身份。它不創建連接、不領取任務、不選擇 native run_id，也不維護在線狀態或執行嘗試。

## 文件

每个远端登记使用 `~/.agentuse/profiles/<name>.yaml`。登记时导入 OpenSSH Ed25519 私钥，验证 Server 身份并签名挑战。成功后保存 `server`、`namespace`、`client-id`、`server-fingerprint`、`client-key-data`，文件权限为 `0600`。仅提供地址和 namespace 无法完成登记。

`setting.yaml` 选择启动时连接的 Profile。具体目录和配置见[客户端服务](../../docs/platform/clientService/readme.md)。

## 內置 local

local 始終存在，不聲明在 profiles/*.yaml 中，不連接中心。它提供本機輸入入口，使用同一 sessionService、harnessService、公共事件和 native run 查詢；不創建 local 專用的 run/attempt、結果賬本或執行協議。

local conversation 的任意標題保存在 conversation.yaml，目錄使用 UUID；標題不能作爲文件路徑。遠端 conversation 標識來自其來源，namespace 保持隔離。

## 查詢與邊界

| 接口 | 行爲 |
|---|---|
| List / Views | 返回啓動快照及 local；Views 不含私钥或访问票据 |
| GetByID | 解析本機來源，不切換執行中任務的身份 |
| 註冊 / 保存 / 移除 | 更新 YAML，重啓後生效 |

同一來源下的實際 run UUID仍由 harnessctl 分配，不能用 server 派發 ID 替代。不同 endpoint 的工作目錄、session 和公開查詢互相隔離；憑據只傳給該來源的調用，不通過修改進程全局環境切換。

中心輸入分配、公共事件確認和業務 CLI 憑據屬於 run/server_connection.go 的傳輸邊界；endpointService 不解釋這些業務狀態。刪除來源配置不刪除本機歷史，不代表授權重新執行舊輸入。

endpointService 直接讀寫 profiles/*.yaml，並在本包內負責 URL 規範化與 endpoint_id 推導。身份規則不放入通用文件工具；YAML 原子寫入和路徑檢查使用 fileutil。
