// 配置命令调用受控文件和平台身份链，不开放监听端口。
package main

import (
	"context"
	"log"

	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/perconfig"
)

// configurePersonnel 只把数据库交给内部命令，不记录文件路径、内容或登录名。
func configurePersonnel(ctx context.Context, db *localdb.Database) error {
	log.Print("【人事-配置命令】请求={}")
	// 未连接数据库时不得读取或执行任何配置内容。
	if db == nil || db.Client == nil {
		return perconfig.ErrInvalid
	}
	return perconfig.RunFromEnv(ctx, db.Client)
}
