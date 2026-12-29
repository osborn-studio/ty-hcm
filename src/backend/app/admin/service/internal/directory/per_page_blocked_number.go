// 发号待核来自本单在用的保留数和公司号段，不能从他人占号推断。
package directory

import (
	"slices"

	"entgo.io/ent/dialect/sql"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// joinBlockedNumber 只取本修订尚未释放的新号预留，同一原单的旧修订不得混入。
func joinBlockedNumber(q *sql.Selector) {
	hold, series := sql.Table(h.Table), sql.Table(s.Table)
	q.LeftJoin(hold).On(q.C(r.FieldTenantID), hold.C(h.FieldTenantID)).On(q.C(r.FieldCaseID), hold.C(h.FieldCaseID)).
		On(q.C(r.FieldID), hold.C(h.FieldRevisionID)).OnP(sql.And(sql.IsNull(hold.C(h.FieldEndedAt)), sql.In(hold.C(h.FieldState), "WAITING", "RESERVED")))
	q.LeftJoin(series).On(hold.C(h.FieldTenantID), series.C(s.FieldTenantID)).On(hold.C(h.FieldSeriesID), series.C(s.FieldID))
	q.AppendSelectAs(hold.C(h.FieldState), "number_hold").AppendSelectAs(series.C(s.FieldState), "number_series")
}

// numberIssue 审批人仍有效也可能要等核号。被冻结的原号段不等于已经发尽。
func (t *approvalTicket) numberIssue() string {
	state, _ := t.row.Value("number_series")
	if state == "EXHAUSTED" {
		return "PER_NUMBER_EXHAUSTED"
	}
	hold, _ := t.row.Value("number_hold")
	if state == "FROZEN" || state == "RECHECK" || hold == "WAITING" {
		return "PER_NUMBER_PENDING"
	}
	return ""
}

// numberActions 待核期间保留撤回和查看，不能从未知状态发起换人、继续或终止。
func (t *approvalTicket) numberActions(i *api.WorkItem) {
	issue := t.numberIssue()
	if issue == "" || t.owners == nil || i.Execution == "CHECKING" || i.Issue == "PER_PERIOD_LOCK" {
		return
	}
	if i.State != "PENDING" && i.State != "BLOCKED" && i.State != "APPROVED" {
		return
	}
	i.Issue = issue
	if issue == "PER_NUMBER_EXHAUSTED" && i.Execution == "BLOCKED" {
		return
	}
	i.Pending = false
	i.Actions = slices.DeleteFunc(i.Actions, func(a string) bool { return a != "WITHDRAW" })
	// 处置资格和回避链均沿用本单节点。
	if t.resolverPermit("REASSIGN") && !t.owners.excluded(t.me.Person, t.aliases) {
		i.Actions = append(i.Actions, "VIEW_BLOCKED")
	}
}

// numberWaiting 待核原单仅有核实提示，配置双人复核仍走原入口。
func numberWaiting(i *api.WorkItem) bool {
	return i.Issue == "PER_NUMBER_PENDING" || i.Issue == "PER_NUMBER_EXHAUSTED" && i.Execution != "BLOCKED"
}
