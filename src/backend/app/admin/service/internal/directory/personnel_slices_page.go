// 结论、快照、统计和分页只使用同一事务内的可见行，隐藏片不参与任何计数。
package directory

import (
	"cmp"
	"crypto/hmac"
	"slices"
	"strings"
	// 可见行、事实水位和统计工具均取自同一事务。
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperchange"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// preview 依次完成结论、快照和凭据核对，任何一步失败都不返回部分结果。
func (b *payrollBatch) preview() (*api.PersonnelPayrollReply, error) {
	totals, err := b.conclude()
	if err != nil {
		return nil, err
	}
	if err = b.stamp(totals); err != nil {
		return nil, err
	}
	// 二页起或携带快照时须与本次签发的凭据一致。
	if err = b.matched(); err != nil {
		return nil, err
	}
	return b.answer(totals), nil
}

// conclude 核对受控问题后按稳定键排序并统计可见行；可见行缺身份、类型或摘要时不形成结果。
func (b *payrollBatch) conclude() (perroll.Totals, error) {
	if err := b.controlled(); err != nil {
		return perroll.Totals{}, err
	}
	slices.SortFunc(b.items, payrollOrder)
	// 存在任何资料问题或隐藏缺口时，获权行均不得标为可计薪；借调行始终不可计薪。
	for _, row := range b.items {
		row.NonPayable = row.NonPayable || b.blocked() || row.Kind == "SECONDMENT"
	}
	totals, err := perroll.Count(b.counted())
	if err != nil {
		return perroll.Totals{}, roles.ErrConflict
	}
	return totals, nil
}

// controlled 只接受约定的受控问题代码，去重排序后才进入响应和快照。
func (b *payrollBatch) controlled() error {
	for _, code := range b.issues {
		// 非受控的问题代码不能进入响应。
		if !slices.Contains(payrollIssues, code) {
			return roles.ErrConflict
		}
	}
	slices.Sort(b.issues)
	b.issues = slices.Compact(b.issues)
	return nil
}

// blocked 存在任何资料问题或隐藏缺口时整组不可采用。
func (b *payrollBatch) blocked() bool {
	return b.incomplete || len(b.issues) > 0
}

// adoptable 仅当本月该组有获权行、资料完整、无阻断且由当前登录账套主核算时才可采用；
// 拟核对账套与当前登录账套不同（如只读汇总）时只提供核对，不给可采用结论。
func (b *payrollBatch) adoptable() bool {
	return len(b.items) > 0 && !b.blocked() && b.target == b.Actor.BookID
}

// payrollOrder 人员、雇佣、任职段、月内首日和行摘要依次为序，同值次序稳定。
func payrollOrder(a, b *api.PersonnelPayrollRow) int {
	return cmp.Or(strings.Compare(a.PersonNo, b.PersonNo), strings.Compare(a.EmploymentNo, b.EmploymentNo),
		strings.Compare(a.SegmentNo, b.SegmentNo), strings.Compare(a.MonthFirst, b.MonthFirst), strings.Compare(a.Digest, b.Digest))
}

// stamp 事实水位按企业推进，签名固定条件、页大小、依赖、可见结果和结论，不含页码和快照引用。
func (b *payrollBatch) stamp(t perroll.Totals) error {
	id, err := b.Tx.HcmPerChange.Query().Where(hcmperchange.TenantID(b.access.q.Tenant)).Order(ent.Desc(hcmperchange.FieldID)).FirstID(b.ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	// 页码和快照引用不参与签名，同一条件下各页共用同一凭据；零值字段按默认值省略。
	q := proto.Clone(b.request).(*api.PersonnelPayrollQuery)
	q.Page, q.Snapshot = 0, ""
	slices.Sort(b.sources)
	b.snapshot = rosterSeal("payroll-page", b.identity, q, id, b.sources, t.Digest, b.issues, b.adoptable())
	return nil
}

// matched 首页可不带快照；二页起或携带快照时须与本次签发的凭据一致，条件或事实变化即拒绝。
func (b *payrollBatch) matched() error {
	old := b.request.Snapshot
	if old == "" && b.request.Page <= 1 {
		return nil
	}
	if !hmac.Equal([]byte(old), []byte(b.snapshot)) {
		return roles.ErrConflict
	}
	return nil
}

// answer 统计和分页来自同一事务及同一可见投影。
func (b *payrollBatch) answer(t perroll.Totals) *api.PersonnelPayrollReply {
	// 页码零值与省略相同，超出末页时保留总计。
	start, end := payrollPage(b.request.Page, b.request.Size, len(b.items))
	out := &api.PersonnelPayrollReply{Issues: b.issues, Eligible: b.adoptable(), Snapshot: b.snapshot,
		People: uint32(t.People), Employments: uint32(t.Jobs), Segments: uint32(t.Segments), Payable: uint32(t.Payable), Rows: uint32(t.Rows)}
	out.Items = append(out.Items, b.items[start:end]...)
	return out
}

// counted 只把可见行交给统计，人员、雇佣、段和份额均使用受控编号。
func (b *payrollBatch) counted() []perroll.Visible {
	out := make([]perroll.Visible, 0, len(b.items))
	for _, r := range b.items {
		out = append(out, perroll.Visible{Person: r.PersonNo, Job: r.EmploymentNo, Segment: r.SegmentNo, Kind: r.Kind, Share: r.Share, Digest: r.Digest})
	}
	return out
}

// payrollPage 返回页内起止下标；零值页码与省略相同，超出末页不产生下标。
func payrollPage(page, size int32, total int) (start, end int) {
	width, number := int(size), max(1, int(page))
	if width == 0 {
		width = 20
	}
	// 先判断是否超出末页，避免最大页号乘法溢出。
	if number-1 > (total-1)/width {
		return 0, 0
	}
	start = (number - 1) * width
	return start, min(start+width, total)
}
