// 用工变更只改变类型期间和实际席位，保留入职、原试用起止和正式状态。
package directory

import (
	"context"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// relationRange 每段岗位和日期随草稿冻结，供审批和执行重新核权。
type relationRange struct {
	Store   string          // 实际门店
	Segment string          // 相关原段
	Period  orgfacts.Period // 仅需变更的日期
}

// relationWork 当前事务读取的全部用工、岗位和名额差额，禁止从客户端复用。
type relationWork struct {
	*termChange                   // 当前异动
	status      *ent.HcmPerTerm   // 原状态和计划试用期间
	history     []*ent.HcmPerTerm // 已生效的用工类型
	posts       []*transferPart   // 覆盖实际交集的所有原段
	needs       []per.SeatNeed    // 尚未按新类型裁剪的原段需求
	expected    per.SeatDelta     // 按逐岗交集计算的本次送审差额
	exemptions  map[string]string // 逐段核准的免占原因号
	order       data.SeatOrder    // 当前修订的整组受理
}

// CreateRelation 转全职必须明确占用，禁止夹带另设试用、工资或直接修改工号。
func (w Workflow) CreateRelation(ctx context.Context, in *api.PersonnelRelationRequest) (*api.PersonnelApprovalReceipt, error) {
	if !validRelation(in) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	err := w.runPERScope(ctx, data.MoveScope(in.EmploymentNo), true, func(x *workSession) error {
		p := &perstore.TermProof{Axis: "RELATION", Day: in.EffectiveOn, Job: in.EmploymentNo, Service: "PER_MOVE", Value: in.Relation}
		t, err := x.localTicket(in.ObjectId, in.ExpectedVersion, p)
		if err != nil {
			return err
		}
		// 首次受理按完整意图防重，工作版本和公司由共用建单逻辑核实。
		out, err = t.requestMove(in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// relationMove 新入口固定通过原单办理，不能以旧批准件修改关系。
func (t *approvalTicket) relationMove() bool { return t.directMove() && t.body.Term.Axis == "RELATION" }

// relationPermit 涉及的每一店均须有覆盖实际交集的授权，不能只核第一家店。
func (t *approvalTicket) relationPermit(m *scopeproof.Colleague, q policy.Request) bool {
	for _, r := range t.body.RelationRanges {
		q.Objects = []string{t.issuedObject(r.Store)}
		q.Date = r.Period.From
		if q.Objects[0] == "" || !t.storePermit(m, q, r.Store) {
			return false
		}
		// 含末日的授权必须覆盖到排他止日之前。
		if r.Period.Until != "" {
			end, err := time.Parse(time.DateOnly, r.Period.Until)
			if err != nil {
				return false
			}
			q.Date = end.AddDate(0, 0, -1).Format(time.DateOnly)
			if !t.storePermit(m, q, r.Store) {
				return false
			}
		}
	}
	return true
}

// readRelation 同一申请在送审、批准和执行时都重查完整履历，不能把今天的在职段当成追溯清单。
func (t *approvalTicket) readRelation(q perstore.Lookup) (*termChange, error) {
	v := &termChange{approvalTicket: t, q: q, proof: *t.body.Term}
	w := &relationWork{termChange: v}
	t.relation = w
	if err := w.originalJob(); err != nil {
		return nil, err
	}
	if err := w.readPeriods(); err != nil {
		return nil, err
	}
	if err := w.positions(); err != nil {
		return nil, err
	}
	// 草稿不抢额，实际送审后复验必须恰好沿用该修订持有的差额。
	if v.row == nil {
		return v, nil
	}
	if err := v.checkMoveDocket(); err != nil {
		return nil, err
	}
	return v, w.reviewSeats()
}

// originalJob 仅按当前企业账套与工作版本受理，从正式本人读取自然人键。
func (w *relationWork) originalJob() error {
	p, q := w.proof, w.q
	if !per.IsKnownRelation(p.Value) || p.Target != nil {
		return roles.ErrConflict
	}
	job, err := w.Tx.HcmPerEmployment.Query().Where(j.TenantID(q.Tenant), j.OriginBookID(q.Book), j.EmployerKey(p.Company), j.EmploymentNo(p.Job), j.Version(q.Version),
		j.ExitRefIsNil(), j.ValidFromLTE(q.Day), j.Or(j.ValidUntilIsNil(), j.ValidUntilGT(q.Day))).ForUpdate().Only(w.ctx)
	if err != nil {
		return termLookupError(err)
	}
	w.job = job
	return w.moveSubject()
}

// readPeriods 只认核准的 STATUS 和 RELATION 轴，试用已过期也不推断自动转正。
func (w *relationWork) readPeriods() error {
	rows, err := w.Tx.HcmPerTerm.Query().Where(h.TenantID(w.q.Tenant), h.EmploymentID(w.job.ID), h.ReplacedByIsNil(), h.AxisIn("RELATION", "STATUS")).
		Order(ent.Asc(h.FieldValidFrom, h.FieldID)).ForShare().All(w.ctx)
	if err != nil {
		return err
	}
	w.activeTerms(rows)
	if err = w.periodEnd(); err != nil {
		return err
	}
	w.digest = orgDigest(w.subject, w.job, rows, w.proof)
	return nil
}

// activeTerms 只读生效日的状态，另保留完整类型史核对后继。
func (w *relationWork) activeTerms(rows []*ent.HcmPerTerm) {
	for _, r := range rows {
		if r.Axis == "RELATION" {
			w.history = append(w.history, r)
		}
		if r.ValidFrom.After(w.q.Day) || r.ValidUntil != nil && !w.q.Day.Before(*r.ValidUntil) {
			continue
		}
		// 排他约束保证同一日每轴最多一条，缺失仍须阻断。
		if r.Axis == "RELATION" {
			w.previous = r
		} else {
			w.status = r
		}
	}
}

// periodEnd 只改到下一次实际生效的类型变更，不允许同日起点或跨断档延展。
func (w *relationWork) periodEnd() error {
	s, r := w.status, w.previous
	if s == nil || r == nil || !r.ValidFrom.Before(w.q.Day) || r.ValueKey == w.proof.Value && w.body.RelationExempt == nil || !per.IsKnownRelation(r.ValueKey) {
		return roles.ErrConflict
	}
	if s.ValueKey != "REGULAR" && (s.ValueKey != "PROBATION" || s.PlannedUntil == nil || !s.ValidFrom.Before(*s.PlannedUntil)) {
		return roles.ErrConflict
	}
	w.proof.Last = ""
	if r.ValidUntil != nil {
		w.proof.Last = r.ValidUntil.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	return nil
}

// jobRange 原始历史按本段实际期间与新类型相交，整日边界不依赖进程时区。
func (w *relationWork) jobRange(s *ent.HcmPerSegment) relationRange {
	span := rosterSpan(s.ValidFrom, s.ValidUntil)
	span.From = max(span.From, w.proof.Day)
	if end := w.previous.ValidUntil; end != nil && (s.ValidUntil == nil || end.Before(*s.ValidUntil)) {
		span.Until = end.Format(time.DateOnly)
	}
	return relationRange{Store: fmt.Sprint(s.OrgID), Segment: s.SegmentNo, Period: span}
}
