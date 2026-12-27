// 已采用的日明细只能经独立核准后逐日追加。重签核对自身不产生投递。
package directory

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	follow "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/roles"
)

// payrollCorrection 只接收本次已核准的差异引用、授权操作人和新命令。
type payrollCorrection struct {
	now    payrollRevision     // 已复核的任职及批准件
	actor  data.FollowupActor  // 更正命令的当前办理人
	change data.FollowupChange // 指向具体采用日的前件及差异
	at     time.Time           // 更正事务时点
}

// correctDay 在原批锁内再核原片、实收和更正前件，借用原交接事务追加一版。
func (c payrollSigning) correctDay(ctx context.Context, tx *ent.Tx, q data.FollowupRequest, x payrollCorrection) error {
	if q.Source.Kind != "PAY" || x.now.proof == q.Proof || x.actor.Command == q.Actor.Command || x.change.PaidBasis != 0 {
		return roles.ErrConflict
	}
	// 已替代的前件只能由仓储按原更正凭据回读，不能再要求它是现行版。
	prior, err := c.correctionPrior(ctx, tx, q, x.change)
	if err != nil {
		return err
	}
	if prior.SupersededAt == nil {
		err = c.checkCorrection(ctx, tx, q, x)
	} else {
		err = c.proofs(ctx, tx, true)
	}
	if err != nil {
		return err
	}
	return x.register(ctx, tx, q)
}

// correctionPrior 用同一来源的首版绑定签发快照，后续采用凭据只与指定的前件比较。
func (c payrollSigning) correctionPrior(ctx context.Context, tx *ent.Tx, q data.FollowupRequest, change data.FollowupChange) (*ent.HcmPerFollowup, error) {
	days, err := q.Source.Days(q.Period, q.Zone)
	if err != nil || len(days) != 1 || days[0].From == nil || tx == nil || c.batch == nil || q.Resume {
		return nil, roles.ErrConflict
	}
	if c.batch.TenantID != q.Source.TenantID || c.batch.BookID != q.BookID || q.Target == "" || q.EmploymentID < 1 {
		return nil, roles.ErrConflict
	}
	// 同一当地日按原来源批量取首版与前件，完整版本链仍交给交接仓储核对。
	d := days[0]
	rows, err := tx.HcmPerFollowup.Query().Where(follow.TenantID(q.Source.TenantID), follow.BookID(q.BookID), follow.EmploymentID(q.EmploymentID),
		follow.ItemKey(d.Item), follow.FromDay(*d.From), follow.UntilDay(*d.Until), follow.Or(follow.Edition(1), follow.ID(change.Prior))).
		Order(ent.Asc(follow.FieldEdition)).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || rows[0].Edition != 1 || rows[0].ProofRef != c.snapshot {
		return nil, roles.ErrConflict
	}
	return payrollPrior(rows[len(rows)-1], q, change)
}

// payrollPrior 区分首版原件和已经采用的更正件，防止换用其他版的核准依据。
func payrollPrior(row *ent.HcmPerFollowup, q data.FollowupRequest, change data.FollowupChange) (*ent.HcmPerFollowup, error) {
	if row.ID != change.Prior || row.Edition != change.Edition || row.ProofRef != q.Proof {
		return nil, roles.ErrConflict
	}
	if (q.Change == nil) != (row.CorrectionKey == nil) || q.Change != nil && q.Change.Key != *row.CorrectionKey {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// checkCorrection 新命令只承接真实已采用、已重验的现行日版本。
func (c payrollSigning) checkCorrection(ctx context.Context, tx *ent.Tx, q data.FollowupRequest, x payrollCorrection) error {
	prior, err := c.reviewDay(ctx, tx, q, x.now)
	if err != nil {
		return err
	}
	if !prior.Changed || x.change.Prior != prior.Followup || x.change.Edition != prior.Edition || x.change.Version != prior.Version {
		return roles.ErrConflict
	}
	return nil
}

// register 新更正与重试都用原核准请求，复用交接仓储的同键异义和前件检查。
func (x payrollCorrection) register(ctx context.Context, tx *ent.Tx, q data.FollowupRequest) error {
	// 保留原工作、日期和下游范围，禁止在日更正中改成月末补差。
	q.Actor, q.At, q.Proof, q.Change = x.actor, x.at, x.now.proof, &x.change
	ids, err := data.RegisterFollowups(ctx, tx, q)
	if err == nil && (len(ids) != 1 || ids[0] == x.change.Prior) {
		return roles.ErrConflict
	}
	return err
}
