// 清除记录的启动接线、首次启用、核对、修复和启动守卫。
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/purgelog"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// purgeSignCommand 只在离线机器上执行，不连接数据库。
const purgeSignCommand = "per-purge-sign"

// 固定错误只说明原因，不带路径和人员。
var (
	errPurgeUnset = errors.New("没有设置 PLAT_PER_PURGE_JOURNAL_DIR")
	errPurgeFirst = errors.New("首次启用清除记录须设置 PLAT_PER_PURGE_JOURNAL_FIRST=1")
	errPurgeKeys  = errors.New("没有登记企业密钥")
	errPurgeStale = errors.New("数据库比清除记录旧，疑似启用了旧备份。须先做恢复后的再次清除")
)

// purgeReport 一家企业的核对结果，供保管人与另存的记录对照。
type purgeReport struct {
	Tenant  int64  `json:"tenant"`            // 企业
	Created bool   `json:"created,omitempty"` // 本次新建
	Water   int64  `json:"water"`             // 水位
	No      int64  `json:"no"`                // 最后行号
	Sum     string `json:"sum"`               // 最后校验值
}

// purgeRepaired 一家企业的修复结果。
type purgeRepaired struct {
	Tenant int64  `json:"tenant"` // 企业
	Saved  string `json:"saved"`  // 另存的半条文件名，没有残缺时为空
}

// purgeCommand 五个清除维护命令。
func purgeCommand(name string) bool {
	return slices.Contains([]string{"per-purge-init", "per-purge-check", "per-purge-repair", "per-purge-export", purgeSignCommand}, name)
}

// openPurgeStore 目录没有设置、不存在或权限过宽时返回错误，不自动创建。
func openPurgeStore() (*purgelog.Store, error) {
	dir := os.Getenv("PLAT_PER_PURGE_JOURNAL_DIR")
	if dir == "" {
		return nil, errPurgeUnset
	}
	return purgelog.Open(dir)
}

// purgeDeps 装配日常清除的依赖，并给出启动日志。没有记录目录时不装配，资料保持待处理。
func purgeDeps(keys *data.PersonnelKeys) (service.DuePurgeDeps, string) {
	store, err := openPurgeStore()
	if err != nil {
		return service.DuePurgeDeps{}, "PER_PURGE_DISABLED 到期清除没有启用，到期资料不会删除，保持待处理。原因：" + err.Error()
	}
	deps := service.DuePurgeDeps{Journal: data.NewPurgeLedger(store, keys)}
	// 外置文件只有设置了材料目录才能删除和查证。
	if os.Getenv("PLAT_PER_MATERIAL_DIR") != "" {
		deps.Objects, deps.WithLock = perstore.PurgeObjects{Refused: perstore.PurgeClosed}, perstore.WithPurgeObject
	}
	return deps, "PER_PURGE_ENABLED 到期清除已接入清除记录，每家企业核对通过后才会删除"
}

// guardPurgeLedger 发现启用了旧备份就拒绝启动。记录不可用时只停清除，不影响其他业务。
func guardPurgeLedger(ctx context.Context, db *ent.Client) error {
	store, err := openPurgeStore()
	if errors.Is(err, errPurgeUnset) {
		return nil
	}
	if err != nil {
		log.Printf("PER_PURGE_UNAVAILABLE %v", err)
		return nil
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	// 任何一家企业的库变旧都不开放服务。
	for _, tenant := range data.InstalledPersonnelKeys().Tenants() {
		if purgeStale(ctx, db, store, tenant) {
			return errPurgeStale
		}
	}
	return nil
}

// purgeStale 核对不了时按不旧处理并写日志，清除本身会因同一原因停下。
func purgeStale(ctx context.Context, db *ent.Client, store *purgelog.Store, tenant int64) bool {
	behind, err := data.PurgeLedgerBehind(ctx, db, store, tenant)
	if err != nil {
		log.Printf("PER_PURGE_UNAVAILABLE tenant=%d %v", tenant, err)
		return false
	}
	if behind {
		log.Printf("PER_PURGE_STALE tenant=%d %v", tenant, errPurgeStale)
	}
	return behind
}

// purgeTenants 取得记录目录和已登记密钥的企业。
func purgeTenants() (*purgelog.Store, []int64, error) {
	store, err := openPurgeStore()
	if err != nil {
		return nil, nil, err
	}
	tenants := data.InstalledPersonnelKeys().Tenants()
	if len(tenants) == 0 {
		return nil, nil, errPurgeKeys
	}
	return store, tenants, nil
}

// purgeInit 首次启用。已启用且相符的企业不改动，丢失或换过文件时拒绝。
func purgeInit(ctx context.Context, db *localdb.Database) error {
	log.Print("【人事资料-启用清除记录】请求={}")
	if os.Getenv("PLAT_PER_PURGE_JOURNAL_FIRST") != "1" {
		return purgeFailed(0, errPurgeFirst)
	}
	store, tenants, err := purgeTenants()
	if err != nil {
		return purgeFailed(0, err)
	}
	// 每家企业各有一份记录，逐家登记。
	ctx = viewer.NewSystemViewerContext(ctx)
	for _, tenant := range tenants {
		created, err := data.RegisterPurgeLedger(ctx, db.Client, store, tenant)
		if err != nil {
			return purgeFailed(tenant, err)
		}
		// 建好后立即按日常规则核对一次。
		if err = reportPurge(ctx, db, store, purgeReport{Tenant: tenant, Created: created}); err != nil {
			return err
		}
	}
	return nil
}

// purgeCheck 按日常规则核对，输出行号和校验值。
func purgeCheck(ctx context.Context, db *localdb.Database) error {
	log.Print("【人事资料-核对清除记录】请求={}")
	store, tenants, err := purgeTenants()
	if err != nil {
		return purgeFailed(0, err)
	}
	// 遇到第一家核不过的企业就停下报告。
	ctx = viewer.NewSystemViewerContext(ctx)
	for _, tenant := range tenants {
		if err = reportPurge(ctx, db, store, purgeReport{Tenant: tenant}); err != nil {
			return err
		}
	}
	return nil
}

// reportPurge 核对一家企业并输出结果。
func reportPurge(ctx context.Context, db *localdb.Database, store *purgelog.Store, out purgeReport) error {
	status, err := data.NewPurgeLedger(store, data.InstalledPersonnelKeys()).Status(ctx, db.Client, out.Tenant)
	if err != nil {
		return purgeFailed(out.Tenant, err)
	}
	out.Water, out.No, out.Sum = status.Water, status.No, status.Sum
	return writeMaintJSON(maintStdio().Out, out)
}

// purgeRepair 只截掉末尾半条并另存原字节。改动、缺号和丢失都不在此修复。
func purgeRepair(ctx context.Context) error {
	log.Print("【人事资料-修复清除记录】请求={}")
	store, tenants, err := purgeTenants()
	if err != nil {
		return purgeFailed(0, err)
	}
	// 没有残缺的企业不改动任何文件。
	for _, tenant := range tenants {
		saved, err := store.Repair(ctx, tenant)
		if err != nil {
			return purgeFailed(tenant, err)
		}
		if err = writeMaintJSON(maintStdio().Out, purgeRepaired{Tenant: tenant, Saved: saved}); err != nil {
			return err
		}
	}
	return nil
}

// purgeFailed 命令入口只显示错误类型，具体原因在此写入日志。
func purgeFailed(tenant int64, err error) error {
	log.Printf("PER_PURGE_COMMAND_FAILED tenant=%d %v", tenant, err)
	return err
}
