package controller

import "encoding/json"

// Request types are shared by HTTP decoding and Huma schema generation.
type harnessScopeBody struct {
	Scope string `json:"scope" enum:"private,namespace" doc:"仅设备登记人可用，或向当前空间所有成员公开"`
}

type renameConversationBody struct {
	Title string `json:"title" doc:"新的会话名称，去除首尾空白后不能为空"`
}

type answerRunBody struct {
	Answer json.RawMessage `json:"answer" doc:"harnessctl request 对应的原生 JSON 答案"`
}

type answerRunResponse struct {
	State string `json:"state" enum:"pending" doc:"已入队，等待 Client 确认"`
}

type apiErrorBody struct {
	Error string `json:"error"`
}
