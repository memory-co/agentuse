package fileutil

import "errors"

var ErrInstanceRunning = errors.New("这台机器已启动 AgentUse Client。请将多个 Server 注册到同一个 profiles 目录，重启现有 Client 后生效")
