// 判断一个账号是不是系统管理员，规则与管理时段相同。
package adminscope

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// Holder 要判断的账号。调用方已锁住账号和企业，并确认账号正常使用。
type Holder struct {
	Tenant uint32    // 企业
	User   uint32    // 账号
	At     time.Time // 核验时刻
}

// Manages 账号现在或已预约管理本企业任一启用账套。口令没设好、暂时锁住的人仍算管理员。
func (h Holder) Manages(ctx context.Context, db *ent.Client) (bool, error) {
	// 缺少条件时不能回答“不是管理员”。
	if ctx == nil || db == nil || h.Tenant == 0 || h.User == 0 || h.At.IsZero() {
		return false, ErrUnavailable
	}
	rows, err := (&timeline{db: db, tenantID: h.Tenant, at: h.At, duty: true}).run(ctx)
	if err != nil {
		return false, err
	}
	// 任一账套有覆盖就算。
	for _, w := range rows {
		if w.UserID == h.User {
			return true, nil
		}
	}
	return false, nil
}
