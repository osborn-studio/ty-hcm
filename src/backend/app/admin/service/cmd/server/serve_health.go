// 健康检查接线独立成文件，启动入口只保留一行调用。
package main

import (
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/server"
)

// registerHealth 健康检查不经 Wire 和接口契约，只在正式启动时注册，就绪状态取自当前数据库。
func registerHealth(bundle serverBundle, db *localdb.Database) {
	server.RegisterHealth(bundle.Server, db.Ready)
}
