// 导入暂存件到期清理由正式定时入口发起，与到期清除共用企业密钥和删除互斥。
package service

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// sweepDuePages 单轮最多连续推进的页数，余下留给下一轮。
const sweepDuePages = 5

// RunDueUploadSweeps 定时入口：逐企业按已登记清理指令清理到期或已归单的暂存件。
// 未登记清理任务或未安装删除互斥时，本企业不封闭、不删除、不回填。
func RunDueUploadSweeps(ctx context.Context, db *ent.Client, keys *data.PersonnelKeys, at time.Time) (int, error) {
	if db == nil || keys == nil || at.IsZero() {
		return 0, roles.ErrInvalid
	}
	done, failure := 0, error(nil)
	for _, tenant := range keys.Tenants() {
		count, err := sweepTenant(ctx, tenantSweep{db: db, keys: keys, tenant: tenant, at: at})
		done += count
		if err != nil && failure == nil {
			failure = fmt.Errorf("企业 %d: %w", tenant, err)
		}
	}
	return done, failure
}

// tenantSweep 一个企业的暂存清理输入，保持定时入口参数集中。
type tenantSweep struct {
	db     *ent.Client         // 隔离企业库
	keys   *data.PersonnelKeys // 企业密钥目录
	tenant int64               // 当前企业
	at     time.Time           // 本轮时点
}

// sweepTenant 只从登记的任务队列取本企业的清理指令，不按企业行自行推定作业身份。
func sweepTenant(ctx context.Context, in tenantSweep) (int, error) {
	ring := in.keys.Tenant(in.tenant)
	if ring == nil {
		return 0, nil
	}
	repo := data.UploadRepo{Store: data.SecretRepo{DB: in.db, Keys: ring, Jobs: sweepJobs()}}.At(in.at)
	return sweepPages(ctx, repo, in.tenant)
}

// sweepJobs 清理作业和事务外删除互斥都由正式装配提供，缺失即拒绝。
func sweepJobs() data.MaterialJobs {
	return data.MaterialJobs{Sweep: data.RegisteredSweep, WithParts: perstore.WithMaterialParts}
}

// sweepPages 按上次游标推进，返回零表示本轮已到尾部。
func sweepPages(ctx context.Context, repo data.UploadRepo, tenant int64) (int, error) {
	done, after := 0, int64(0)
	for page := 0; page < sweepDuePages; page++ {
		next, err := repo.Sweep(ctx, tenant, after)
		if err != nil || next == 0 {
			return done, err
		}
		done++
		after = next
	}
	return done, nil
}
