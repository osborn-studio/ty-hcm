// 导入暂存件到期清理由正式定时入口发起，与到期清除共用企业密钥和删除互斥。
package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"weak"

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

// sweepScope 只在同一个库、同一家企业内续扫，游标不延长数据库连接的寿命。
type sweepScope struct {
	db     weak.Pointer[ent.Client] // 当前服务使用的隔离客户端。
	tenant int64                    // 已登记清扫任务的企业。
}

// sweepOffsets 记录未扫完的末号和本趟上界。重启后从头对账，已清回执不会再次升版。
var sweepOffsets sync.Map

// sweepPages 预算用尽后从末号续扫，扫尾后重新核对早期前缀下的迟到写和失败页。
func sweepPages(ctx context.Context, repo data.UploadRepo, tenant int64) (int, error) {
	scope := sweepScope{db: weak.Make(repo.Store.DB), tenant: tenant}
	start, _ := sweepOffsets.LoadOrStore(scope, data.SweepWindow{})
	window, done := start.(data.SweepWindow), 0
	var failure error
	// 同时触发的旧轮次不得覆盖其他轮次已经保存的进度。
	defer func() { scope.save(start.(data.SweepWindow), window) }()
	for page := 0; page < sweepDuePages; page++ {
		next, err := repo.SweepPage(ctx, tenant, window)
		failure = errors.Join(failure, err)
		// 选页前失败时没有安全的前进依据，保留上次已处理的末号。
		if next.After == 0 && err != nil {
			break
		}
		if next.After != 0 && err == nil {
			done++
		}
		window = next
		if next.After == 0 || next.After == next.Through {
			break
		}
	}
	return done, failure
}

// save 到界或查空时重头对账，未选页的错误保留原位置。
func (s sweepScope) save(start, next data.SweepWindow) {
	if next.After == 0 || next.After == next.Through {
		sweepOffsets.CompareAndDelete(s, start)
		return
	}
	sweepOffsets.CompareAndSwap(s, start, next)
}
