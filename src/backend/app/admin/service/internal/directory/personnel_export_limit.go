// 对外预览按企业、自然人和账套在滚动一分钟窗口内限频：企业排他锁内在私有库的独立限流文件中核对并登记，不写任何业务表。
package directory

import (
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// ExportWindow 预览额度的滚动窗口，同时是重试提示的上限。
const ExportWindow = time.Minute

// ExportLimited 对外文件或预览在滚动窗口内的次数已用尽，由入口映射为统一的频率限制。
type ExportLimited struct {
	Wait time.Duration // 距窗口内最早一次登记失效的剩余时长
}

// Error 只给出受控说明，不含条件、快照或账号。
func (e ExportLimited) Error() string { return "文件或预览超过频率限制" }

// ExportWait 取出限频拒绝的剩余等待时长，时长恒为正；其他错误返回 false。
func ExportWait(err error) (time.Duration, bool) {
	var e ExportLimited
	if errors.As(err, &e) {
		return e.Wait, true
	}
	return 0, false
}

// admit 只有对外预览核对并登记预览额度；内部签发重算另计文件额度，不占预览次数。
func (b *payrollBatch) admit(preview bool) error {
	if !preview {
		return nil
	}
	return reservePreview(b.exportQuota())
}

// exportQuota 仅从授权上下文和锁内时刻生成，不能由请求指定。
func (x *rosterSession) exportQuota() perstore.ExportQuota {
	return perstore.ExportQuota{Tenant: int64(x.Actor.TenantID), Book: x.Actor.BookID, Person: x.access.q.Actor, Now: x.Now}
}

// reservePreview 授权后和最终筛选前登记一次预览。
func reservePreview(q perstore.ExportQuota) error {
	wait, err := q.Preview()
	if err != nil {
		return err
	}
	// 窗口内登记已满时不再取数，由入口映射为统一的频率限制并带回剩余等待时长。
	if wait > 0 {
		return ExportLimited{Wait: wait}
	}
	return nil
}
