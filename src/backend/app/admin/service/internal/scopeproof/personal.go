// 本人只读快照不携带附加业务动作或其他成员标识。
package scopeproof

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
)

// Personal 的行和时间必须来自同一已复验选择的只读事务。
type Personal struct {
	BookID int64     // 已选账套，原装配为零。
	Zone   string    // 核算日历的 IANA 名称。
	At     time.Time // 同一快照的判定时刻。
	Rows   []Row     // 本人当前有效的独立条件。
}

// BookZone 只核对服务端会话已经选择的账套，不读取其他候选。
func BookZone(ctx context.Context, db *ent.Client, tenant uint32, id int64) (string, error) {
	b, err := db.HcmBook.Query().Where(hcmbook.TenantID(int64(tenant)), hcmbook.ID(id), hcmbook.Status("ENABLED")).Select(hcmbook.FieldTimeZone).Only(ctx)
	// 被停用的账套交由原有选账失效逻辑处理。
	if ent.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	// 时区异常不能借宿主时区核算，也不能将故障解释为失权。
	if b.TimeZone == "" || b.TimeZone == "Local" {
		return "", errors.New("账套未配置有效核算时区")
	}
	if _, err = time.LoadLocation(b.TimeZone); err != nil {
		return "", err
	}
	return b.TimeZone, nil
}
