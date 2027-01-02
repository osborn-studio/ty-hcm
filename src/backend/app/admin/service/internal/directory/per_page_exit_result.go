// 已确认离职按生效截止日核期，以实际办理证据和当前交接为准。
package directory

import (
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	hold "go-wind-admin/app/admin/service/internal/data/ent/hcmperhold"
	"go-wind-admin/app/admin/service/internal/flowstore"
	"go-wind-admin/app/admin/service/internal/per"
	"strings"
	"time"
)

// exitResult 汇集同一份工作的在办事项与暂缓原因。
type exitResult struct {
	closed int    // 实际办结的自定义项数
	system int    // 本版系统交接总数
	done   int    // 已核清系统项数
	hold   string // 当前暂缓说明
}

// exitResults 同批回查所有事项的暂缓状态，不能逐人查询。
func (x *workSession) exitResults(jobs map[int64]*pageTicket, rows []*ent.HcmPerFollowup) error {
	proofs, err := x.exitProofs(jobs)
	if err != nil {
		return err
	}
	holds, err := x.Tx.HcmPerHold.Query().Where(hold.TenantID(int64(x.Actor.TenantID)), hold.FollowupIDIn(followupRowIDs(rows)...), hold.EndedAtIsNil()).All(x.ctx)
	if err != nil {
		return err
	}
	pending := map[int64]bool{}
	for _, h := range holds {
		pending[h.FollowupID] = true
	}
	// 交接按工作聚合，办理人仅取对应原单当版的实际确认凭据。
	totals := exitTotals(rows, pending)
	for _, p := range jobs {
		result := totals[valueOf(p.doc.EmploymentID)]
		p.exitFields(result)
		p.exitReceipts(proofs[p.doc.RevisionID], result)
	}
	return nil
}

// exitTotals 交接补记和闭环按最新事项计算，缺少结论的事项不得算作结清。
func exitTotals(rows []*ent.HcmPerFollowup, pending map[int64]bool) map[int64]exitResult {
	out := map[int64]exitResult{}
	for _, r := range rows {
		key := valueOf(r.EmploymentID)
		v := out[key]
		// 实际出现的系统事项按最新一版统计，其他工作的交接不计入。
		if r.Kind != "CUSTOM" {
			v.system++
		}
		if r.Status != "CLOSED" || r.ClosedAt == nil || pending[r.ID] {
			v.hold = exitHold(v.hold, r)
		} else if r.Kind == "CUSTOM" {
			v.closed++
		} else {
			v.done++
		}
		out[key] = v
	}
	return out
}

// unchecked 没有核对结果时的说法，不能写成未结清或已结清。
const unchecked = "还没核对"

// exitHold 具体结清问题优先于通用的待核文案。
func exitHold(prior string, r *ent.HcmPerFollowup) string {
	if r.Status == "VERIFY" {
		return uncheckedHold(prior, r.Kind)
	}
	if r.Kind == "PAY" || r.Kind == "SETTLEMENT" {
		return "工资未结清"
	}
	if r.Kind == "DISPUTE" && prior != "工资未结清" {
		return "争议未了"
	}
	return firstText(prior, "交接未完成")
}

// uncheckedHold 只剩工资或争议没核对时写明是哪一项，还有别的没核对就不单列。
func uncheckedHold(prior, kind string) string {
	named := map[string]string{"PAY": "工资", "SETTLEMENT": "工资", "DISPUTE": "争议"}
	text := named[kind] + unchecked
	if prior == "" || prior == text {
		return text
	}
	// 前面已有明确没结清的，那一条更要紧。
	if strings.HasSuffix(prior, unchecked) {
		return unchecked
	}
	return prior
}

// exitProofs 只取本企业本账套当版离职的确认和替代核实两类事实。
func (x *workSession) exitProofs(jobs map[int64]*pageTicket) (map[int64][]*ent.HcmPerEvidence, error) {
	ids := make([]int64, 0, len(jobs))
	for id := range jobs {
		ids = append(ids, id)
	}
	rows, err := x.Tx.HcmPerEvidence.Query().Where(ev.TenantID(int64(x.Actor.TenantID)), ev.BookID(x.Actor.BookID), ev.RevisionIDIn(ids...), ev.Or(ev.EventKeyHasPrefix("EXIT_CONFIRM-"), ev.EventKeyHasPrefix("EXIT_VERIFY-"))).Order(ent.Desc(ev.FieldID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64][]*ent.HcmPerEvidence{}
	for _, r := range rows {
		out[r.RevisionID] = append(out[r.RevisionID], r)
	}
	return out, nil
}

// exitReceipts 实际确认人和发起人分开，永久失权核实只接受同一查验版本。
func (p *pageTicket) exitReceipts(rows []*ent.HcmPerEvidence, v exitResult) {
	t := p.t
	if t.execution == nil {
		return
	}
	for _, r := range rows {
		if strings.HasPrefix(r.EventKey, fmt.Sprintf("EXIT_CONFIRM-%d-", t.execution.ID)) {
			p.handledBy(r)
			break
		}
		if p.validReplacement(r) {
			p.replaceExit = true
			break
		}
	}
	// 预计清除日不代表已清除，不读取待清除资料本身。
	if p.item.Execution == "APPLIED" && p.read("handover") && p.currentExit() {
		p.purgeDate(v)
	}
}

// handledBy 同一成员号换绑后不借当前名字冒充历史办理人。
func (p *pageTicket) handledBy(r *ent.HcmPerEvidence) {
	m := p.t.team.Members[uint32(r.MemberID)]
	if m != nil && m.BindingID == r.BindingID && m.Person == r.ActorKey {
		p.row.HandledBy = textPtr(m.Name)
	}
}

// purgeDate 期限取业务日次日起的原规则，暂缓时不出现误导日期。
func (p *pageTicket) purgeDate(v exitResult) {
	if v.hold != "" {
		p.row.PurgeHold = &v.hold
		return
	}
	zone := p.t.team.Book.TimeZone
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return
	}
	due, err := (per.RetentionClock{Zone: zone}).Work(p.row.EffectiveOn, per.ExitCorrection{})
	if err == nil && !due.At.IsZero() {
		p.row.PurgeOn = textPtr(due.At.In(loc).Format(time.DateOnly))
	}
}

// validReplacement 只认本次截止代和执行版本的永久失权核实，禁止核实人自办替代。
func (p *pageTicket) validReplacement(r *ent.HcmPerEvidence) bool {
	t, c := p.t, p.cut
	if c == nil || c.State != "PENDING" || r.PrincipalKey != nil || r.BindingID == t.me.BindingID || !strings.HasPrefix(r.EventKey, "EXIT_VERIFY-") {
		return false
	}
	if !p.sameVerification(r) {
		return false
	}
	// 经办与独立核实双方仍须具备本次动作资格。
	current, err := flowstore.Read(t.execution, t.Value.Owner.PersonKey)
	if err != nil || !t.validInstruction(current) {
		return false
	}
	e := entryExecution{approvalTicket: t, current: current}
	return e.mayReplace(r)
}

// mayReplace 核实人历史绑定和本次申请人分别验权，执行仍由原替代流程复核。
func (e *entryExecution) mayReplace(r *ent.HcmPerEvidence) bool {
	m := e.team.Members[uint32(r.MemberID)]
	if m == nil || m.BindingID != r.BindingID || m.Person != r.ActorKey || e.partyRoot(m.Person) == e.partyRoot(e.me.Person) {
		return false
	}
	if !e.replacementPermit(workActor(m), "VERIFY_EXIT_REPLACEMENT") {
		return false
	}
	return e.replacementPermit(workActor(e.me), "EXIT_REPLACE") && e.permit(e.me, "entry", "submit", "DRAFT")
}

// sameVerification 只接受当前执行及截止代核实记录，不沿用历史替代权限。
func (p *pageTicket) sameVerification(r *ent.HcmPerEvidence) bool {
	var v exitVerification
	c, e := p.cut, p.t.execution
	if json.Unmarshal(r.Basis, &v) != nil || v.Execution != e.ID || v.Version != e.Version || v.Cut != c.ID {
		return false
	}
	return v.Epoch == c.CutoffEpoch && v.Last == p.row.EffectiveOn && v.Loss != "" && v.Revision == p.doc.RevisionID && r.Digest == orgDigest(v)
}
