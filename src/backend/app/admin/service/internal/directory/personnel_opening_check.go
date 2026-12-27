// 人组待核只在统一人员锁内按原尝试重读，跨账套采用继续交原事务处理。
package directory

import (
	"context"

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
	if c.Store == nil || c.Related == nil || c.Read == nil {
		return perstore.OpeningDecision{}, roles.ErrForbidden
	}
	var d perstore.OpeningDecision
	op := roles.AccountOperation{Related: c.Related, Write: true}
	// 取锁后重读全组凭据，不在两次检验间传递可写计划。
	op.Run = func(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		var err error
		d, err = data.InspectOpening(ctx, tx, int64(c.Actor.TenantID), func() (data.OpeningAttempt, error) {
			q, e := c.Read(ctx, tx, s)
			if e != nil {
				return data.OpeningAttempt{}, e
			}
			// 交给期初检查的凭据须与锁内经办人一致。
			return q.checked(ctx, tx, c.Actor)
		})
		return err
	}
	if e := c.Store.WithWork(ctx, c.Actor, op); e != nil {
		return perstore.OpeningDecision{}, e
	}
	return d, nil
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
