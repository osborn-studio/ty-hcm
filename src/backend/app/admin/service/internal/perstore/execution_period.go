// 受阻检查按真实业务期间、公司、账套和核准版本进行，不按错误文字授权终止。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperperiodlock"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/flow"
	"time"
)

// ExecutionPeriods 保留全部交集，公司和实际撤锁时刻与业务日分别判断。
type ExecutionPeriods struct {
	Business  string                  // 服务端冻结的处理分类。
	Companies []string                // 派出、接收各侧。
	Books     []int64                 // 各侧实际主核算账套。
	From      time.Time               // 实际改写首日。
	Until     *time.Time              // 首个不改写的日期，空表示尚无上界。
	Aliases   map[string]string       // 账号背后的核准自然人。
	Locks     []*ent.HcmPerPeriodLock // 本次查实的交集。
	Policies  []*ent.HcmPerPolicy     // 只用于核准与摘要，不进入事件正文。
}

// Periods 主库现查，已撤销或尚未启用的锁不得构成阻碍。
func (s *ExecutionRecord) Periods(ctx context.Context, tx *ent.Tx, w *ExecutionPeriods) error {
	d := s.Docket
	books := w.Books
	if len(books) == 0 {
		books = []int64{d.BookID}
	}
	q := tx.HcmPerPeriodLock.Query().Where(l.TenantID(d.TenantID), l.BookIDIn(books...), l.CompanyKeyIn(w.Companies...),
		l.BusinessCodeIn("PER", d.Kind, w.Business, s.Row.HandlerCode), l.ActivatedAtLTE(s.At), l.Or(l.RevokedAtIsNil(), l.RevokedAtGT(s.At)),
		l.Or(l.ValidUntilIsNil(), l.ValidUntilGT(w.From)))
	if w.Until != nil {
		q.Where(l.ValidFromLT(*w.Until))
	}
	rows, err := q.Order(ent.Asc(l.FieldID)).All(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	w.Locks = rows
	return w.approved(ctx, tx, d.TenantID)
}

// approved 每段的原核准均必须存在，不能只认一条或只检查日期。
func (w *ExecutionPeriods) approved(ctx context.Context, tx *ent.Tx, tenant int64) error {
	var ids []int64
	for _, v := range w.Locks {
		ids = append(ids, v.PolicyID)
	}
	rows, err := tx.HcmPerPolicy.Query().Where(p.TenantID(tenant), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	w.Policies = rows
	var parties []int64
	for _, v := range rows {
		if v.MakerBindingID == nil || v.CheckerBindingID == nil || v.DecisionAt == nil || v.State != "CONFIRMED" || v.Kind != "APPROVAL" || v.VoidedAt != nil {
			return flow.ErrConflict
		}
		parties = append(parties, *v.MakerBindingID, *v.CheckerBindingID)
	}
	actors, err := tx.HcmPersonBinding.Query().Where(b.IDIn(parties...)).All(ctx)
	if err != nil {
		return err
	}
	return w.verify(actors)
}

// verify 锁定、原配置和双方身份逐条核对，上游缺核准时保持封闭。
func (w *ExecutionPeriods) verify(rows []*ent.HcmPersonBinding) error {
	people := map[int64]string{}
	for _, v := range rows {
		key := v.PersonKey
		if canonical := w.Aliases[key]; canonical != "" {
			key = canonical
		}
		people[v.ID] = key
	}
	policies := map[int64]*ent.HcmPerPolicy{}
	for _, v := range w.Policies {
		a, b := people[*v.MakerBindingID], people[*v.CheckerBindingID]
		proof := policyVersion{maker: a, checker: b, spec: string(v.Spec), approvalRef: v.ApprovalRef, digest: v.Digest}
		if !proof.independent() || !proof.hasEvidence() {
			return flow.ErrConflict
		}
		policies[v.ID] = v
	}
	return w.coverage(policies)
}

// coverage 用配置实际核准时刻及适用区间验证锁本身，防止跨期借用。
func (w *ExecutionPeriods) coverage(policies map[int64]*ent.HcmPerPolicy) error {
	for _, v := range w.Locks {
		p := policies[v.PolicyID]
		if p == nil || v.ProofKey == "" || p.DecisionAt.After(v.ActivatedAt) || v.ValidFrom.Before(p.ValidFrom) {
			return flow.ErrConflict
		}
		if p.ValidUntil != nil && (v.ValidUntil == nil || v.ValidUntil.After(*p.ValidUntil)) {
			return flow.ErrConflict
		}
	}
	return nil
}
