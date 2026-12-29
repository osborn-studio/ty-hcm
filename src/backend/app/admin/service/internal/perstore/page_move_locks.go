// 异动列表一次批量查账套中的生效锁，再用同一条核准校验逐单取交集。
package perstore

import (
	"context"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperperiodlock"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/per"
	"slices"
	"time"
)

// MoveLocks 包含本次账套的在用锁和核准人，没有跨请求缓存。
type MoveLocks struct {
	Tenant, Book int64                              // 实际选账
	At           time.Time                          // 核验时点
	locks        map[string][]*ent.HcmPerPeriodLock // 公司范围
	evidence     map[int64]moveSignature            // 当前核准人和版本
}

// moveSignature 原件和签署人的最小复核字段。
type moveSignature struct {
	Preparer, Reviewer int64      // 真实签署绑定
	ID                 int64      // 政策编号
	Maker, Checker     string     // 核准双方
	Ref, Digest        string     // 核准依据和摘要
	Body               []byte     // 原件
	Approved, Start    time.Time  // 通过与起日
	End                *time.Time // 政策排他末日
}

// Load 待生效单共用两次查询，锁只在本次事务有效。
func (m *MoveLocks) Load(ctx context.Context, tx *ent.Tx, companies []string) error {
	rows, err := tx.HcmPerPeriodLock.Query().Where(l.TenantID(m.Tenant), l.BookID(m.Book), l.CompanyKeyIn(companies...), l.ActivatedAtLTE(m.At), l.Or(l.RevokedAtIsNil(), l.RevokedAtGT(m.At))).All(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	m.locks = map[string][]*ent.HcmPerPeriodLock{}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		m.locks[r.CompanyKey] = append(m.locks[r.CompanyKey], r)
		ids = append(ids, r.PolicyID)
	}
	// 缺签或已废止的原件不可授权登记受阻。
	var signs []moveSignature
	err = tx.HcmPerPolicy.Query().Where(p.TenantID(m.Tenant), p.IDIn(ids...), p.State("CONFIRMED"), p.Kind("APPROVAL"), p.VoidedAtIsNil(), p.DecisionAtNotNil()).Modify(joinMoveSigners).Scan(ctx, &signs)
	m.evidence = map[int64]moveSignature{}
	for _, s := range signs {
		m.evidence[s.ID] = s
	}
	return err
}

// joinMoveSigners 同一政策的两人必须分别关联实际人员，不能用另一项审批签名代替。
func joinMoveSigners(q *sql.Selector) {
	a, c := sql.Table(b.Table).As("preparer"), sql.Table(b.Table).As("reviewer")
	q.Join(a).On(a.C(b.FieldID), q.C(p.FieldMakerBindingID))
	q.Join(c).On(c.C(b.FieldID), q.C(p.FieldCheckerBindingID))
	q.Select().AppendSelectAs(q.C(p.FieldID), "id").AppendSelectAs(a.C(b.FieldPersonKey), "maker").AppendSelectAs(c.C(b.FieldPersonKey), "checker")
	q.AppendSelectAs(a.C(b.FieldID), "preparer").AppendSelectAs(c.C(b.FieldID), "reviewer")
	q.AppendSelectAs(q.C(p.FieldApprovalRef), "ref").AppendSelectAs(q.C(p.FieldDigest), "digest").AppendSelectAs(q.C(p.FieldSpec), "body")
	q.AppendSelectAs(q.C(p.FieldDecisionAt), "approved").AppendSelectAs(q.C(p.FieldValidFrom), "start").AppendSelectAs(q.C(p.FieldValidUntil), "end")
}

// Check 只把业务码、公司和实际改写期间都相符的锁交给执行复核。
func (m *MoveLocks) Check(w *ExecutionPeriods) error {
	_, skip := per.PeriodLockCodes(w.Business)
	for _, company := range w.Companies {
		for _, r := range m.locks[company] {
			if slices.Contains(skip, r.BusinessCode) || r.ValidUntil != nil && !r.ValidUntil.After(w.From) || w.Until != nil && !r.ValidFrom.Before(*w.Until) {
				continue
			}
			if err := m.evidence[r.PolicyID].check(w, r); err != nil {
				return err
			}
			w.Locks = append(w.Locks, r)
		}
	}
	return nil
}

// check 复用执行签署人与期间校验，不借当前用户的绑定替代签名。
func (s moveSignature) check(w *ExecutionPeriods, r *ent.HcmPerPeriodLock) error {
	a, c := s.Preparer, s.Reviewer
	policy := &ent.HcmPerPolicy{ID: s.ID, MakerBindingID: &a, CheckerBindingID: &c, Spec: s.Body, ApprovalRef: s.Ref, Digest: s.Digest, DecisionAt: &s.Approved, ValidFrom: s.Start, ValidUntil: s.End}
	local := ExecutionPeriods{Locks: []*ent.HcmPerPeriodLock{r}, Policies: []*ent.HcmPerPolicy{policy}, Aliases: w.Aliases}
	return local.verify([]*ent.HcmPersonBinding{{ID: a, PersonKey: s.Maker}, {ID: c, PersonKey: s.Checker}})
}
