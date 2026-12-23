// 对外工资预览按企业、账号和账套在滚动一分钟窗口内限频：企业排他锁内在私有库的独立限流文件中核对并登记，不写任何业务表。
package directory

import (
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// ExportWindow 预览额度的滚动窗口，同时是重试提示的上限。
const ExportWindow = time.Minute

// exportQuota 一个滚动窗口内允许的对外预览次数。
const exportQuota = 60

// ExportLimited 对外预览在滚动窗口内的次数已用尽，由入口映射为统一的频率限制。
type ExportLimited struct {
	Wait time.Duration // 距窗口内最早一次登记失效的剩余时长
}

// Error 只给出受控说明，不含条件、快照或账号。
func (e ExportLimited) Error() string { return "工资预览超过频率限制" }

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
	return b.reservePreview()
}

// reservePreview 在企业排他锁内、授权后和取数前核对并登记一次预览；额度用尽即拒绝且不留下本次登记，由入口映射为频率限制。
func (b *payrollBatch) reservePreview() error {
	// 稳定键只绑定企业、账号和账套的不可逆摘要：重新登录、切换筛选都不另起额度，也不留查询人员或会话信息。
	key := orgDigest("PER_PAYROLL_PREVIEW", b.Actor.TenantID, b.Actor.BookID, b.Actor.UserID)
	// 窗口边界取锁内读取的数据库时钟；私有库缺失、损坏或读写失败一律关闭处理，不默许放行。
	wait, err := perstore.ReserveExport(key, b.Now, ExportWindow, exportQuota)
	if err != nil {
		return err
	}
	// 窗口内登记已满时不再取数，由入口映射为统一的频率限制并带回剩余等待时长。
	if wait > 0 {
		return ExportLimited{Wait: wait}
	}
	return nil
}
