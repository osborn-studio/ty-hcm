// 未核清或已核实确有成误的对不上与本人异议阻断到岗确认。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/flow"
)

// arrivalIssues 同修订存在未解决或已确认的对不上/异议时拒绝首次确认。
func (s *ExecutionRecord) arrivalIssues(ctx context.Context, tx *ent.Tx) error {
	e := s.Row
	rows, err := tx.HcmPerArrival.Query().Where(a.TenantID(e.TenantID), a.BookID(e.BookID), a.CaseID(s.Docket.CaseID), a.RevisionID(e.RevisionID)).All(ctx)
	if err != nil {
		return err
	}
	// 只有明确核实异议失效后才放行，缺失核实结果仍阻断。
	if ArrivalPending(rows) {
		return flow.ErrConflict
	}
	return nil
}

// ArrivalPending 改期与首次到岗确认使用相同的异议、消息和查验覆盖规则。
func ArrivalPending(rows []*ent.HcmPerArrival) bool {
	if ArrivalIssuePending(rows) {
		return true
	}
	for _, row := range rows {
		if row.Kind == "MESSAGE" && ArrivalMessageState(rows, row) == "" {
			return true
		}
	}
	return false
}

// ArrivalIssuePending 任一对不上或本人异议未被 INVALID 结论消除即阻断确认。
func ArrivalIssuePending(rows []*ent.HcmPerArrival) bool {
	for _, issue := range rows {
		// 只判断异议类事实，其他事实由原亲验规则处理。
		if issue.Kind != "OBJECTION" && issue.Kind != "MISMATCH" {
			continue
		}
		// 找到指向本异议的失效核实结论才视为已核清。
		if !arrivalIssueDismissed(rows, issue.ID) {
			return true
		}
	}
	return false
}

// arrivalIssueDismissed 核实结论必须指向原异议且为失效，不能跨事实抵销。
func arrivalIssueDismissed(rows []*ent.HcmPerArrival, id int64) bool {
	for _, row := range rows {
		// 只接受同修订中指向本异议的 INVALID 结论。
		if row.PriorID != nil && *row.PriorID == id && row.Kind == "INVALID" {
			return true
		}
	}
	return false
}
