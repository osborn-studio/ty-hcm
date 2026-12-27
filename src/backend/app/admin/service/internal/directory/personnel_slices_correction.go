// 已采用的日明细只能经独立核准后逐日追加。重签核对自身不产生投递。
package directory

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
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
	if q.Source.Kind != "PAY" || q.Proof != c.snapshot || x.now.proof == q.Proof || x.actor.Command == q.Actor.Command || x.change.PaidBasis != 0 {
		return roles.ErrConflict
	}
	prior, err := c.reviewDay(ctx, tx, q, x.now)
	if err != nil {
		return err
	}
	if !prior.Changed || x.change.Prior != prior.Followup || x.change.Edition != prior.Edition || x.change.Version != prior.Version {
		return roles.ErrConflict
	}
	// 保留原工作、日期和下游范围，禁止在日更正中改成月末补差。
	q.Actor, q.At, q.Proof, q.Change = x.actor, x.at, x.now.proof, &x.change
	ids, err := data.RegisterFollowups(ctx, tx, q)
	if err == nil && (len(ids) != 1 || ids[0] == prior.Followup) {
		return roles.ErrConflict
	}
	return err
}
