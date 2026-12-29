// 只由人工环境的编译映射加载。与正式夹具 shift0037 一样仅偏移本实例锁内时间。
package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// manualClock 保留 PostgreSQL 加锁之后返回的真实时分秒。
func manualClock(db *ent.Client) {
	db.HcmTenantGuard.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			v, err := next.Query(ctx, q)
			rows, ok := v.([]struct {
				Version int64     // 控制行版本
				Stamp   time.Time // 锁内数据库时刻
			})
			// 只处理租户控制行的读时操作。
			if err == nil && ok && len(rows) == 1 && !rows[0].Stamp.IsZero() {
				rows[0].Stamp = manualTime(rows[0].Stamp)
			}
			return v, err
		})
	}))
}

// manualTime 日期文件由本机管理命令原子替换，首启为零，重启沿用上次偏移。
func manualTime(now time.Time) time.Time {
	raw, err := os.ReadFile(filepath.Join(os.Getenv("PER_RUN"), "days"))
	days, parseErr := strconv.Atoi(string(raw))
	// 损坏时中止本次处理，不能静默回到昨天。
	if err != nil || parseErr != nil || days < 0 || days > 99999 {
		panic("人工业务日期不可读")
	}
	return now.Add(time.Duration(days) * 24 * time.Hour)
}
