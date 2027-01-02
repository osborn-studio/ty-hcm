// 受控维护命令只按单个已知名称分发，未识别入口不连接数据库。
package main

import (
	"context"

	"go-wind-admin/app/admin/service/internal/localdb"
)

// dispatchMaintCommand 将维护命令路由到各自文件，main.go 只保留一行接入。
func dispatchMaintCommand(ctx context.Context, db *localdb.Database, args []string) (bool, error) {
	if len(args) != 1 {
		return false, nil
	}
	// 只有显式完整命令名才会进入受控维护事务。
	switch args[0] {
	case "per-conversion-trial":
		return true, conversionTrial(ctx, db)
	case "per-conversion-transfer":
		return true, conversionTransfer(ctx, db)
	case "per-key-reseal":
		return true, keyReseal(ctx, db)
	case "per-key-retire":
		return true, keyRetire(ctx, db)
	default:
		return dispatchPurgeCommand(ctx, db, args[0])
	}
}

// dispatchPurgeCommand 清除记录的四个连库命令。离线签名不经过这里。
func dispatchPurgeCommand(ctx context.Context, db *localdb.Database, name string) (bool, error) {
	switch name {
	case "per-purge-init":
		return true, purgeInit(ctx, db)
	case "per-purge-check":
		return true, purgeCheck(ctx, db)
	case "per-purge-repair":
		return true, purgeRepair(ctx)
	case "per-purge-export":
		return true, purgeExport(ctx, db)
	default:
		return false, nil
	}
}
