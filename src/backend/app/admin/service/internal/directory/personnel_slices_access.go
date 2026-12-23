// 工资预览只认单份完整的 per.roster 授权和当前登录账套，不跨角色拼接，也不透露隐藏片。
package directory

import (
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// payrollRead 必须以原文读取的名册字段，缺任何一项的授权不参与预览。
var payrollRead = []string{"staffNo", "personNo", "company", "employmentNo", "segmentNo", "position", "payGroup", "store", "origin", "period",
	"kind", "worksite", "orgId", "orgVersion", "share", "fte", "payor", "currency", "bookId"}

// payrollIssues 是计算方只能追加的受控问题代码，其他代码不得进入响应。
var payrollIssues = []string{"MISSING_VERSION", "OVERLAP", "COST_UNBALANCED", "PENDING"}

// open 严格校验条件后，按固定顺序固定授权、组织与核算范围。
func (b *payrollBatch) open(s SelfAccess) error {
	span, target, err := payrollInput(b.request)
	if err != nil {
		return roles.ErrInvalid
	}
	b.span, b.target = span, target
	// 拟核对账套只决定可采用结论，可见范围仍由当前登录账套和门店授权决定。
	if err = b.grants(s); err != nil {
		return err
	}
	// 按固定顺序对所有依赖做版本核对。
	for _, step := range []func() error{b.principal, b.organization, b.books} {
		if err = step(); err != nil {
			return err
		}
	}
	return nil
}

// payrollInput 月份、雇主、工资组和主核算账套必填；页码零值与省略相同，负数及超限拒绝。
func payrollInput(q *api.PersonnelPayrollQuery) (orgfacts.Period, int64, error) {
	if q == nil || len(q.Snapshot) > 128 || q.Page < 0 || q.Size < 0 || q.Size > 100 || !payrollKey(q.Company) || !payrollKey(q.PayGroup) {
		return orgfacts.Period{}, 0, orgfacts.ErrInvalid
	}
	span, err := per.MonthPeriod(q.Month)
	if err != nil {
		return span, 0, err
	}
	// 账套只接受规范的正整数十进制原文，不接受前导零等改写。
	target, err := per.RecordID(q.BookId)
	if err != nil || fmt.Sprint(target) != q.BookId {
		return orgfacts.Period{}, 0, orgfacts.ErrInvalid
	}
	return span, target, nil
}

// payrollKey 雇主和工资组只接受不带首尾空白的受控业务键。
func payrollKey(raw string) bool {
	key, err := per.BusinessKey(raw)
	return err == nil && key == raw
}

// grants 固定本次授权目录，并只保留具备全部必需字段权的单份名册授权。
func (b *payrollBatch) grants(s SelfAccess) error {
	var err error
	// 授权不足时即使当前没有数据也不能执行。
	if b.access, err = s.personnelSnapshot(b.ctx, b.Tx.Client(), b.Now); err != nil {
		return err
	}
	list, err := b.access.rosterPermits(&api.PersonnelRosterQuery{})
	if err != nil {
		return err
	}
	return b.payrollPermits(list)
}

// payrollPermits 只保留名册动作且字段完整的授权；一份都不剩时统一拒绝，不拼接其他授权。
func (b *payrollBatch) payrollPermits(list []rosterPermit) error {
	for _, p := range list {
		// 备注授权和缺必需字段的授权都不参与预览。
		if p.Action == "roster" && p.payrollReady() {
			b.permits = append(b.permits, p)
		}
	}
	// 没有完整的名册授权时返回统一拒绝。
	if len(b.permits) == 0 {
		return roles.ErrForbidden
	}
	return nil
}

// payrollReady 同一份授权须含预览所需的全部原文字段，姓名另须允许掩码或原文。
func (p rosterPermit) payrollReady() bool {
	for _, key := range payrollRead {
		// 任一字段缺原文读取权即不完整。
		if p.mode(key) != "read" {
			return false
		}
	}
	return p.mode("name") != ""
}
