// 显式本机恢复命令，关闭任何自动初始化路径。
package main

import (
	"context"
	"log"

	"go-wind-admin/app/admin/service/internal/adminrecovery"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// recoverAdmin 调用独立的恢复事务，不执行迁移、不改口令、不开放服务。
func recoverAdmin(ctx context.Context, db *localdb.Database) error {
	log.Print("【管理人-本机恢复】请求={}")
	in, err := recoveryInput()
	// 参数不完整时不可执行写事务。
	if err != nil {
		return err
	}
	return adminrecovery.Recover(ctx, db.Client, in)
}
