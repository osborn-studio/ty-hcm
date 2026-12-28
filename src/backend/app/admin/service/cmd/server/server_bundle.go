// 本进程唯一 HTTP 服务与平台服务由 Wire 一次构造，后台任务复用同一实例。
package main

import (
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-wind-admin/app/admin/service/internal/service"
)

// serverBundle 同时提供 HTTP 服务和已装配的平台服务，供启动后台识别复用。
type serverBundle struct {
	Server   *khttp.Server     // 本进程唯一 HTTP 服务
	Platform *service.Platform // 共用平台服务与资料仓储装配
}
