// 人组待核只在统一人员锁内按原尝试重读，跨账套采用继续交原事务处理。
package directory

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// OpeningEvidence 权限、归根及同名核实取当前事务，原尝试、原件和回执分别取得。
type OpeningEvidence struct {
	Attempt perstore.ImportAttempt // 0058 选择的原组
	Receipt perstore.ImportReceipt // 原命令结果
	Group   perstore.OpeningGroup  // 核实后的完整组及依赖
	Verdict string                 // 核对者本次意见
}

// OpeningCheck 只做锁内判定。读取器必须复核操作人、原账套和完整核对资格。
type OpeningCheck struct {
	Store   *roles.Store                                                                   // 平台事务
	Actor   roles.Actor                                                                    // 核对人原会话
	Related func(context.Context, *ent.Tx) ([]uint32, error)                               // 涉及的经办、代理等全部账号
	Read    func(context.Context, *ent.Tx, roles.AccountSnapshot) (OpeningEvidence, error) // 先核全组访问权
}

// Inspect 仅用于预演，事务结束后不可使用返回的计划发起写入。
func (c OpeningCheck) Inspect(ctx context.Context) (perstore.OpeningDecision, error) {
	return c.process(ctx, nil)
}

// OpeningWrite 正式建档服务在本事务按整组计划登记工作及修订，不自行提交。
type OpeningWrite func(context.Context, *ent.Tx, perstore.OpeningPlan) error

// Adopt 重新核对全组，不接受外部预演结果。只在正式建档与转实均成功后提交。
func (c OpeningCheck) Adopt(ctx context.Context, write OpeningWrite) error {
	if write == nil {
		return roles.ErrForbidden
	}
	_, err := c.process(ctx, write)
	return err
}

// process 预演与采用共用相同的经办人、企业锁和逐组核验。
func (c OpeningCheck) process(ctx context.Context, write OpeningWrite) (perstore.OpeningDecision, error) {
	if c.Store == nil || c.Related == nil || c.Read == nil {
		return perstore.OpeningDecision{}, roles.ErrForbidden
	}
	var d perstore.OpeningDecision
	op := roles.AccountOperation{Related: c.Related, Write: true}
	// 取锁后重读全组凭据，不在两次检验间传递可写计划。
	op.Run = func(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		var err error
		d, err = c.lockedPlan(ctx, tx, s, write)
		return err
	}
	if e := c.Store.WithWork(ctx, c.Actor, op); e != nil {
		return perstore.OpeningDecision{}, e
	}
	return d, nil
}

// bind 建档只能读取核准计划副本，席位仍逐一对照核过的原行、镜像和正式段。
func (q OpeningEvidence) bind(ctx context.Context, tx *ent.Tx, d perstore.OpeningDecision, write OpeningWrite) error {
	if d.Action != "APPLY" || q.Receipt.State != "ACCEPTED" {
		return roles.ErrConflict
	}
	p := d.Plan
	p.Pay = maps.Clone(p.Pay)
	p.Create = slices.Clone(p.Create)
	p.Occupy = slices.Clone(p.Occupy)
	if err := write(ctx, tx, p); err != nil {
		return err
	}
	return data.BindOpeningSeats(ctx, tx, q.Receipt, d)
}

// checked 缺镜像不能猜测未受理。结果不明只许查原命令。
func (q OpeningEvidence) checked(ctx context.Context, tx *ent.Tx, a roles.Actor) (data.OpeningAttempt, error) {
	k, g, r := q.Attempt.Ref, q.Group, q.Receipt
	if k.Tenant != int64(a.TenantID) || g.Review.Tenant != k.Tenant || k.Book != a.BookID {
		return data.OpeningAttempt{}, roles.ErrForbidden
	}
	if q.Attempt.Unit.Hire || k != r.Ref || g.Current.Group != k.Group || g.Current.Attempt != k.Attempt {
		return data.OpeningAttempt{}, roles.ErrConflict
	}
	// 结果未明时只许回查，不推定未收或已采用。
	if r.State == "UNKNOWN" {
		return data.OpeningAttempt{Group: g, Status: r.State}, nil
	}
	ledger, e := perstore.LoadImportLedger(ctx, tx.Client(), []perstore.ImportRef{k})
	if e != nil {
		return data.OpeningAttempt{}, e
	}
	if !ledger.ConfirmsOpening(q.Attempt, r, g) {
		return data.OpeningAttempt{}, roles.ErrConflict
	}
	return data.OpeningAttempt{Group: g, Status: r.State, Verdict: q.Verdict}, nil
}

// lockedPlan 每次重试都重新读取当前授权和镜像，只在同一事务采用本次结果。
func (c OpeningCheck) lockedPlan(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot, write OpeningWrite) (perstore.OpeningDecision, error) {
	var q OpeningEvidence
	d, err := data.InspectOpening(ctx, tx, int64(c.Actor.TenantID), func() (data.OpeningAttempt, error) {
		var e error
		q, e = c.Read(ctx, tx, s)
		if e != nil {
			return data.OpeningAttempt{}, e
		}
		return q.checked(ctx, tx, c.Actor)
	})
	// 预演不能写入正式工作，采用失败不得带回计划。
	if err != nil || write == nil {
		return d, err
	}
	return d, q.bind(ctx, tx, d, write)
}
