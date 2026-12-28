// 仅接收共用正式入职产生的工作。审批和执行都通过切换后的真实 HTTP 完成。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/server"
)

// switchGroup47 以真实员工为界，不把先启用的上级或其他门店的工资误作本人的。
type switchGroup47 struct {
	*formal0037                       // 仍使用原企业和两位配置人员
	job         *ent.HcmPerEmployment // 正式入职的原工作
	old         *ent.HcmPerPay        // 实际首笔待遇
	prior       *ent.HcmPerSegment    // 切换前主岗
	seat        *ent.HcmPerSeat       // 切换前实占
	day         time.Time             // 原主岗次日
	policy      int64                 // 本次核准的接收组合
}

// transferRule47 同店单步审批，通过正式配置准备和核准。
func (x *formalMove7) transferRule47(t *testing.T) {
	t.Helper()
	x.grant7(t, x.reader, "transfer", "a")
	x.grant7(t, x.checker, "transfer_approve", "a")
	q := routeDraft11(t, x.approvalEnv, object{"mode": "PERSON", "personKey": "m2"})
	var spec object
	ensure(t, json.Unmarshal(q.Draft.Spec, &spec))
	spec["formKey"], spec["basis"] = "transfer", "group-change"
	raw, err := json.Marshal(spec)
	ensure(t, err)
	q.Draft.Spec, q.Draft.From = raw, x.day
	q.Draft.Key = "PER-MOVE-" + strings.TrimPrefix(q.Draft.Key, "PER-")
	x.confirmDraft11(t, x.maker, x.checkerHR, q)
}

// startSwitch47 首笔缺失直接失败，不能在换组时猜测旧金额或补写期间轴。
func (x *formal0037) startSwitch47(t *testing.T, job *ent.HcmPerEmployment) *switchGroup47 {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	g := &switchGroup47{formal0037: x, job: job, day: job.ValidFrom.AddDate(0, 0, 1)}
	g.old = db.HcmPerPay.Query().Where(p.EmploymentID(job.ID), p.ValidUntilIsNil(), p.ReplacedByIsNil()).OnlyX(ctx)
	g.prior = db.HcmPerSegment.Query().Where(s.EmploymentID(job.ID), s.Kind("PRIMARY"), s.ValidUntilIsNil()).OnlyX(ctx)
	g.seat = db.HcmPerSeat.Query().Where(u.SegmentID(g.prior.ID), u.State("USED"), u.ValidUntilIsNil()).OnlyX(ctx)
	first := db.HcmPerTerm.Query().Where(a.EmploymentID(job.ID), a.Axis("PAY_BASIS"), a.ValidUntilIsNil()).OnlyX(ctx)
	if g.old.PayGroup != "pay2" || g.old.UnitKey != "MONTH" || g.old.Currency != "CNY" || first.ValueKey != fmt.Sprint(g.old.ID) || first.RevisionID != job.RevisionID || g.old.RevisionID != job.RevisionID {
		t.Fatal("入职待遇或期间轴与批准的工作不一致")
	}
	// 首笔期间必须完整存在，随后才发布目标组和单步审批。
	g.checkRelation47(t)
	x.formalOnly47(t)
	(&formalMove7{formal0037: x, entry: job.ValidFrom}).transferRule47(t)
	g.policy = x.nextGroup47(t, g.day)
	return g
}

// input47 只选实际岗位与新工资组，不传工资组合键、旧来源或锁期证明。
func (g *switchGroup47) input47() object {
	target := object{"company": "co1", "objectId": "a", "position": "post1", "departmentId": "4001", "relation": "FULL_TIME", "payGroup": "pay3", "occupy": true, "transferType": "INTERNAL"}
	return object{"requestId": rand.Text(), "kind": "TRANSFER", "objectId": "a", "expectedVersion": fmt.Sprint(g.job.Version), "employmentNo": g.job.EmploymentNo,
		"effectiveOn": g.day.Format(time.DateOnly), "reason": "合成同岗工资组调整", "target": target}
}

// submit47 先拒绝旧目标和同单位夹带新金额，原样重试只能生成一单。
func (g *switchGroup47) submit47(t *testing.T) object {
	t.Helper()
	old := g.input47()
	old["targetKey"], old["targetVersion"] = "transfer-prior", "1"
	g.reader.call(t, movePath44, old, 400)
	extra := g.input47()
	extra["amount"] = "12345.67"
	// 本经办只有调岗资格，必须先拒绝工资用途，不能通过金额错误探知工资。
	denied := g.reader.call(t, movePath44, extra, 403)
	if denied["reason"] != "PER_FORBIDDEN" {
		t.Fatal("无调薪权的经办未被独立拒绝")
	}
	req := g.input47()
	d := g.reader.call(t, movePath44, req, 200)
	if g.reader.call(t, movePath44, req, 200)["caseId"] != d["caseId"] {
		t.Fatal("同一次建单重试产生第二张单")
	}
	return d
}

// unchanged47 锁期拒绝或尚未执行时不切工资和原岗，不额外占用一份编制。
func (g *switchGroup47) unchanged47(t *testing.T) {
	t.Helper()
	db, ctx := g.db.Client, g.ctx
	pay := db.HcmPerPay.Query().Where(p.EmploymentID(g.job.ID)).OnlyX(ctx)
	prior := db.HcmPerSegment.Query().Where(s.EmploymentID(g.job.ID), s.Kind("PRIMARY")).OnlyX(ctx)
	seat := db.HcmPerSeat.GetX(ctx, g.seat.ID)
	if pay.ID != g.old.ID || pay.ValidUntil != nil || prior.ID != g.prior.ID || prior.ValidUntil != nil || seat.Version != g.seat.Version || db.HcmPerSeat.Query().Where(u.State("HELD"), u.QuotaKey(g.seat.QuotaKey)).ExistX(ctx) {
		t.Fatal("换组未生效已改工资、主岗或占位")
	}
}

// apply47 新办、本人审批受限、正式审批、独立确认与重放。
func (g *switchGroup47) apply47(t *testing.T, officer *fixture) {
	t.Helper()
	sent := approvalConfirm(t, g.reader, approvalAction(g.submit47(t), "SUBMIT"))
	g.reader.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	ready := approvalConfirm(t, g.checker, approvalAction(sent, "APPROVE"))
	g.unchanged47(t)
	e := &termEnv{approvalEnv: g.approvalEnv}
	e.confirmMove44(t, officer, ready)
	g.result47(t)
	g.checkRelation47(t)
	g.formalOnly47(t)
}

// result47 新旧工资同日交接，金额密文和雇佣不变，重放没有第二份工资交接。
func (g *switchGroup47) result47(t *testing.T) {
	t.Helper()
	db, ctx := g.db.Client, g.ctx
	rows := db.HcmPerPay.Query().Where(p.EmploymentID(g.job.ID)).Order(ent.Asc(p.FieldValidFrom)).AllX(ctx)
	if len(rows) != 2 || rows[0].ID != g.old.ID || rows[0].ValidUntil == nil || !rows[0].ValidUntil.Equal(g.day) {
		t.Fatal("旧待遇未按实际换组日截止")
	}
	n := rows[1]
	if n.PayGroup != "pay3" || n.UnitKey != "MONTH" || n.Currency != "CNY" || n.PolicyID != g.policy || n.AmountID != g.old.AmountID || !n.ValidFrom.Equal(g.day) || n.ValidUntil != nil {
		t.Fatal("新组合、单位、币种或原金额错误")
	}
	g.resultAxis47(t, n)
	g.resultSeat47(t, n)
}

// resultAxis47 期间轴和交接均按新修订定位，不能串入上级或入职原单。
func (g *switchGroup47) resultAxis47(t *testing.T, n *ent.HcmPerPay) {
	t.Helper()
	db, ctx := g.db.Client, g.ctx
	axis := db.HcmPerTerm.Query().Where(a.EmploymentID(g.job.ID), a.Axis("PAY_BASIS")).Order(ent.Asc(a.FieldValidFrom)).AllX(ctx)
	hand := db.HcmPerHandoff.Query().Where(h.EmploymentID(g.job.ID), h.Kind("PAY_BASIS"), h.RevisionID(n.RevisionID)).OnlyX(ctx)
	if len(axis) != 2 || axis[0].ValidUntil == nil || !axis[0].ValidUntil.Equal(g.day) || axis[1].ValueKey != fmt.Sprint(n.ID) || axis[1].RevisionID != n.RevisionID || !axis[1].ValidFrom.Equal(g.day) || axis[1].ValidUntil != nil || hand.OwnerKey != "co1" {
		t.Fatal("换组轴或交接未接续批准修订")
	}
}

// resultSeat47 同岗只换组沿用原单位，主岗和待遇同一修订生效。
func (g *switchGroup47) resultSeat47(t *testing.T, n *ent.HcmPerPay) {
	t.Helper()
	db, ctx := g.db.Client, g.ctx
	old := db.HcmPerSegment.GetX(ctx, g.prior.ID)
	next := db.HcmPerSegment.Query().Where(s.EmploymentID(g.job.ID), s.Kind("PRIMARY"), s.ValidUntilIsNil()).OnlyX(ctx)
	if old.ValidUntil == nil || !old.ValidUntil.Equal(g.day) || !next.ValidFrom.Equal(g.day) || next.PositionKey != old.PositionKey || next.OrgID != old.OrgID || next.PayGroup != n.PayGroup || next.RevisionID != n.RevisionID {
		t.Fatal("主岗没有与新待遇同日接续")
	}
	now := db.HcmPerSeat.Query().Where(u.SegmentID(next.ID), u.State("USED"), u.ValidUntilIsNil()).OnlyX(ctx)
	if now.UnitKey != g.seat.UnitKey || now.ShareKey != g.seat.ShareKey || now.QuotaKey != g.seat.QuotaKey {
		t.Fatal("换组未沿用原占位")
	}
}

// lockSwitch47 用双人正式核定的调动锁覆盖换组日。激活时刻晚于核准且早于隔日办理。
func (g *switchGroup47) lockSwitch47(t *testing.T) {
	t.Helper()
	zone, err := time.LoadLocation(g.book.TimeZone)
	ensure(t, err)
	day := g.day.Format(time.DateOnly)
	start, err := time.ParseInLocation(time.DateOnly, day, zone)
	ensure(t, err)
	q := g.publication11(t, "APPROVAL", "LOCK", object{"businessCode": "TRANSFER", "activatedAt": start.UTC().Format(time.RFC3339)})
	q.Draft.Key, q.Draft.From = "period-lock", day
	id := g.confirmDraft11(t, g.maker, g.checkerHR, q)
	row := g.db.Client.HcmPerPolicy.GetX(g.ctx, id)
	if row.DecisionAt == nil || row.DecisionAt.After(start) {
		t.Fatal("锁期核准晚于业务时钟，不能把签认无效当作命中锁期")
	}
}

// blocked47 与正例共用同一请求，只改变实际锁期。两次预览不得转为已提交。
func (g *switchGroup47) blocked47(t *testing.T) {
	t.Helper()
	d := g.submit47(t)
	g.reader.call(t, approvalPath+"preview", approvalAction(d, "SUBMIT"), 409)
	g.reader.call(t, approvalPath+"preview", approvalAction(d, "SUBMIT"), 409)
	g.unchanged47(t)
	g.checkRelation47(t)
	g.formalOnly47(t)
}

// checkRelation47 只换组始终沿用入职建立的同一段用工关系。
func (g *switchGroup47) checkRelation47(t *testing.T) {
	t.Helper()
	r := g.db.Client.HcmPerTerm.Query().Where(a.EmploymentID(g.job.ID), a.Axis("RELATION")).OnlyX(g.ctx)
	if r.ValueKey != g.job.RelationKind || !r.ValidFrom.Equal(g.job.ValidFrom) || r.ValidUntil != nil || r.RevisionID != g.job.RevisionID {
		t.Fatal("原始用工关系被换组改写")
	}
}

// formalSwitch47 两人启用首位上级，第二人完整入职建档。只用本次修订定位，不能取到上级。
func formalSwitch47(t *testing.T) (*switchGroup47, *fixture) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: transferActions47})
	job := x.employ0037(t, formalApplicant0037{})
	// 真实调动从同一企业密钥目录解封入职时的工资，不替换金额引用。
	officer := x.approvalAgent(t)
	// 与办理、终审一样，执行资格须覆盖次日锁内时刻。
	m := &formalMove7{formal0037: x, entry: job.ValidFrom}
	m.grant7(t, officer, "transfer_execute", "a")
	officer = perLoginHTTP(t, x.fixture, officer.login)
	for _, actor := range []*fixture{x.reader, x.checker, officer} {
		actor.http = server.NewPersonnelHTTP(actor.platform, actor.db.Client, x.keys)
	}
	return x.startSwitch47(t, job), officer
}

// TestPER0047FormalGroup 空库正式建档后，同岗换组不切断原用工关系、不产生重复交接。
func TestPER0047FormalGroup(t *testing.T) {
	g, officer := formalSwitch47(t)
	g.choose0037(t, g.day.Format(time.DateOnly))
	g.apply47(t, officer)
}

// TestPER0047FormalGroupLock 同样的工作和两份政策，生效日命中调动锁时只能保留草稿。
func TestPER0047FormalGroupLock(t *testing.T) {
	g, _ := formalSwitch47(t)
	g.lockSwitch47(t)
	g.choose0037(t, g.day.Format(time.DateOnly))
	g.blocked47(t)
}
