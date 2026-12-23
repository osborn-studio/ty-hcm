// 工资分段预览复用名册的选账、授权、组织与核算范围，不生成工资，也不写业务事实；对外预览另按
// personnel_export_limit.go 登记限频。
package directory

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// payrollBatch 是一次预览或后续签发共用的整组上下文：入口固定请求、授权和依赖，取数与逐片
// 计算由 personnel_slices_data*.go 完成，结论、快照和分页由 personnel_slices_page.go 完成。
//
// 计算方的固定契约（由 personnel_slices_data*.go 实现，本文件及其同组文件不得改动）：
//
//	func (b *payrollBatch) calculate() error
//
// calculate 只读取 b.ctx、b.Tx、b.Now、b.Actor、b.access、b.org、b.links、b.request、b.span、
// b.target 和 b.permits，向 b.items 追加获权行、向 b.issues 追加受控问题代码、向 b.sources 追加
// 依赖摘要；任一范围不可见时只置 b.incomplete，不留下未获权片的字段、原单或计数。calculate
// 不排序、不分页、不统计、不判定可采用、不写任何持久化。
//
// b.permits 只含具备全部必需字段权的单份 per.roster 授权，以 matches(store, payGroup) 和 Period
// 核对每片的可见性；b.span 为工资月的半开期间；b.target 为拟核对的主核算账套，允许与当前登录
// 账套不同，此时由入口保证不可采用。父段未获权的借调行不得带出原段号。
type payrollBatch struct {
	*rosterSession                            // 当前事务、授权、组织与账套
	request        *api.PersonnelPayrollQuery // 严格校验后的条件
	target         int64                      // 拟核对的主核算账套
	// 下列内容由 calculate 写入，排序和统计前不得返回给外部。
	items      []*api.PersonnelPayrollRow                       // 只含获权行，行摘要覆盖批准依据
	issues     []string                                         // 只含获权片的受控问题代码
	incomplete bool                                             // 当前月整组可见性不完整
	exportRows map[*api.PersonnelPayrollRow]*payrollExportSlice // 快照请求按行指针冻结真实段与批准依据
}

// payrollPlan 预览与内部签发重算共用的入口参数：对外预览改取企业排他锁并登记预览额度，签发重算不占预览次数。
type payrollPlan[T any] struct {
	preview bool                            // 对外工资预览
	query   *api.PersonnelPayrollQuery      // 严格校验后的条件
	deliver func(*payrollBatch) (*T, error) // 结论、快照和分页
}

// PayrollPreview 只在当前登录、选账和单份完整授权下返回一页获权片，并计入对外预览额度。
func (s SelfAccess) PayrollPreview(ctx context.Context, q *api.PersonnelPayrollQuery) (*api.PersonnelPayrollReply, error) {
	return payrollWork(ctx, s, payrollPlan[api.PersonnelPayrollReply]{preview: true, query: q, deliver: (*payrollBatch).preview})
}

// payrollWork 是预览与后续签发的共用入口：与名册共用企业锁、授权版本和事务，装配与计算分离，deliver 取得的是
// 已完成取数和逐片计算的同一批获权行；选账变化即丢弃结果。对外预览取企业排他锁，在授权后、取数前登记预览额度。
func payrollWork[T any](ctx context.Context, s SelfAccess, p payrollPlan[T]) (*T, error) {
	return rosterWork(ctx, s, p.preview, func(x *rosterSession) (*T, error) {
		b := &payrollBatch{rosterSession: x, request: p.query}
		// 条件、授权与依赖先行固定，任何一步失败都不返回结果。
		if err := b.open(s); err != nil {
			return nil, err
		}
		// 授权完成后才核对并登记预览额度，拒绝或后续失败都随事务回滚。
		if err := b.admit(p.preview); err != nil {
			return nil, err
		}
		// 取数和逐片计算交给计算方，失败时不返回任何部分结果。
		if err := b.calculate(); err != nil {
			return nil, err
		}
		return p.deliver(b)
	})
}
