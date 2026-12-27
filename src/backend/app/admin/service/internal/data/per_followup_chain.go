// 核准更正只能追加同一日下一版。事项前件逐版衔接，工作交接另取最近已确认行。
package data

import (
	"context"
	"math"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// FollowupChange 由核准的明细版本与本次差异凭据还原。
type FollowupChange struct {
	PaidBasis  int64  `json:"paidBasis"`  // 仅已单发的补差指定原件
	Prior      int64  `json:"prior"`      // 跟进前件行号
	Edition    int64  `json:"edition"`    // 前一版次
	Version    int64  `json:"version"`    // 前件并发版本
	Key        string `json:"key"`        // 更正凭据
	Difference string `json:"difference"` // 已核差异引用，无金额
}

// valid 不允许将本次核准说明当成下游差额。
func (c FollowupChange) valid(q FollowupRequest) bool {
	daily := c.Prior > 0 && c.Edition > 0 && c.Version > 0
	if !validFollowupKey(c.Key) || !daily && !c.startsMonth(q) {
		return false
	}
	if q.Target == "" {
		return c.Difference == ""
	}
	return c.Difference != q.Proof && perstore.FollowupRef(c.Difference)
}

// startsMonth 首次补差只有原月单发，不能伪造日版前件。
func (c FollowupChange) startsMonth(q FollowupRequest) bool {
	return q.Source.Kind == "PAID" && c.PaidBasis > 0 && len(q.Legacy) > 0 &&
		c.Prior == 0 && c.Edition == 0 && c.Version == 0
}

// followupLedger 每份来源按日取全部版本，先核账套和归属再比较前件。
type followupLedger struct {
	days       map[string][]*ent.HcmPerFollowup // 按明细期间分组
	handoffs   map[int64]*ent.HcmPerHandoff     // 已有交接按行号索引
	deliveries map[int64]*ent.HcmPerDelivery    // 投递按跟进号索引
}

// readLedger 查询次数与范围日数无关。
func (q FollowupRequest) readLedger(ctx context.Context, tx *ent.Tx) (followupLedger, error) {
	rows, err := q.loadHistory(ctx, tx)
	if err != nil {
		return followupLedger{}, err
	}
	h := followupLedger{days: make(map[string][]*ent.HcmPerFollowup), handoffs: make(map[int64]*ent.HcmPerHandoff), deliveries: make(map[int64]*ent.HcmPerDelivery)}
	return q.indexLedger(ctx, tx, h, rows)
}

// indexLedger 查询已按版次递增，校验前件不可断链。
func (q FollowupRequest) indexLedger(ctx context.Context, tx *ent.Tx, h followupLedger, rows []*ent.HcmPerFollowup) (followupLedger, error) {
	var ids []int64
	for _, f := range rows {
		key := followupPeriod(f)
		if !q.belongs(f) || !followsVersion(h.days[key], f) {
			return h, roles.ErrConflict
		}
		h.days[key] = append(h.days[key], f)
		ids = append(ids, f.ID)
	}
	// 空历史不再查关联表。
	if len(ids) == 0 {
		return h, nil
	}
	return h, h.loadLinks(ctx, tx, q.Source.TenantID, ids)
}

// belongs 跨账接续另须双方授权和归属映射，本入口只接受同账。
func (q FollowupRequest) belongs(f *ent.HcmPerFollowup) bool {
	return f.BookID == q.BookID && f.CompanyKey == q.Company && f.SubjectKey == q.Subject &&
		(f.EmploymentID == nil || *f.EmploymentID == q.EmploymentID)
}

// followsVersion 每一条直接前件必须已经失去现行性。
func followsVersion(previous []*ent.HcmPerFollowup, f *ent.HcmPerFollowup) bool {
	if len(previous) == 0 {
		return f.Edition == 1 && f.PriorID == nil
	}
	last := previous[len(previous)-1]
	return last.SupersededAt != nil && followupID(f.PriorID) == last.ID && last.Edition+1 == f.Edition && last.ItemKey == f.ItemKey
}

// loadLinks 不按原交接的申请修订筛选，否则会漏掉同日多次独立更正。
func (h followupLedger) loadLinks(ctx context.Context, tx *ent.Tx, tenant int64, ids []int64) error {
	jobs, err := tx.HcmPerHandoff.Query().Where(hcmperhandoff.TenantID(tenant), hcmperhandoff.FollowupIDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range jobs {
		h.handoffs[row.ID] = row
	}
	// 还原每版关联的投递指令。
	rows, err := tx.HcmPerDelivery.Query().Where(hcmperdelivery.TenantID(tenant), hcmperdelivery.Kind("HANDOFF"),
		hcmperdelivery.FollowupIDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		h.deliveries[followupID(row.FollowupID)] = row
	}
	return nil
}

// nextDay 同一凭据即使后续已有更正，也只允许回读其原结果。
func (q FollowupRequest) nextDay(day perstore.FollowupDay, h followupLedger) (*dailyFollowup, int64, error) {
	rows := h.days[day.Period]
	if len(rows) == 0 {
		return q.newDay(day)
	}
	last := rows[len(rows)-1]
	if last.SupersededAt != nil || last.ItemKey != day.Item {
		return nil, 0, roles.ErrConflict
	}
	// 更正按凭据回查；常规重试不得复活首版。
	if q.Change != nil {
		return q.correct(day, rows, h)
	}
	if q.Resume {
		return q.resume(day, last, h)
	}
	return q.replay(last, h)
}

// replay 目标、差异和原始归属必须与已受理的一致。
func (q FollowupRequest) replay(f *ent.HcmPerFollowup, h followupLedger) (*dailyFollowup, int64, error) {
	if !q.sameItem(f) {
		return nil, 0, roles.ErrConflict
	}
	if q.Target != "" {
		d := h.deliveries[f.ID]
		if !q.samePayload(f, d) {
			return nil, 0, roles.ErrConflict
		}
		// 已办更正不得改交另一份差异。
		if q.Change != nil && f.HandoffID != nil {
			row := h.handoffs[*f.HandoffID]
			if row == nil || row.PayloadRef != q.Change.Difference {
				return nil, 0, roles.ErrConflict
			}
		}
	}
	return nil, f.ID, nil
}

// correct 同一凭据的重放在版本竞争之前处理。
func (q FollowupRequest) correct(day perstore.FollowupDay, rows []*ent.HcmPerFollowup, h followupLedger) (*dailyFollowup, int64, error) {
	c := q.Change
	if !q.validBasis(day, rows, h) {
		return nil, 0, roles.ErrConflict
	}
	for _, f := range rows {
		if f.CorrectionKey != nil && *f.CorrectionKey == c.Key {
			if followupID(f.PriorID) != c.Prior || f.Edition != c.Edition+1 {
				return nil, 0, roles.ErrConflict
			}
			return q.replay(f, h)
		}
	}
	// 在途及承接未结不得新建第二条指令。
	last := rows[len(rows)-1]
	if last.ID != c.Prior || last.Edition != c.Edition || last.Version != c.Version || !h.canCorrect(last) || last.ProofRef == c.Difference {
		return nil, 0, roles.ErrConflict
	}
	return &dailyFollowup{day: day, prior: last, previous: h.previous(rows, q.EmploymentID)}, 0, nil
}

// canCorrect 人工事项没有下游回执；工作交接必须实际确认。
func (h followupLedger) canCorrect(f *ent.HcmPerFollowup) bool {
	if f.Edition == math.MaxInt64 {
		return false
	}
	if f.Routing == "MANUAL" {
		return true
	}
	d := h.deliveries[f.ID]
	if d == nil || d.State != "SUCCESS" || d.ReceiptKey == nil || f.Status == "ACCEPTED" {
		return false
	}
	// 报到仅有原指令确认，工作须另有确认行。
	if f.Routing == "ARRIVAL" {
		return true
	}
	row := h.handoffs[followupID(f.HandoffID)]
	return row != nil && row.State == "CONFIRMED" && row.ReceiptRef != nil
}

// previous 跳过人工、无工作报到或另一份工作，不跳过已确认的更正。
func (h followupLedger) previous(rows []*ent.HcmPerFollowup, job int64) int64 {
	for i := len(rows) - 1; i >= 0; i-- {
		f := rows[i]
		row := h.handoffs[followupID(f.HandoffID)]
		if row != nil && row.FormatCode == "PER_DAY" && row.State == "CONFIRMED" && followupID(row.EmploymentID) == job {
			return row.ID
		}
	}
	return 0
}

// resume 只把从未投递的报到明细接到真实工作；已交和未知结果只回查原键。
func (q FollowupRequest) resume(day perstore.FollowupDay, f *ent.HcmPerFollowup, h followupLedger) (*dailyFollowup, int64, error) {
	if q.routing() != "WORK" {
		return nil, 0, roles.ErrConflict
	}
	if f.Status == "CLOSED" && f.ClosedAt != nil {
		return nil, 0, nil
	}
	// 已投递的旧项只返回原键。
	if f.Routing != "MANUAL" {
		if h.deliveries[f.ID] == nil {
			return nil, 0, roles.ErrConflict
		}
		return nil, f.ID, nil
	}
	if f.EmploymentID != nil || f.ArrivalID == nil || f.Edition == math.MaxInt64 {
		return nil, 0, roles.ErrConflict
	}
	return &dailyFollowup{day: day, prior: f}, 0, nil
}

// supersede 按命令期望的原行和版本整体退出旧版，不改状态、结清凭据及日期。
func (b followupBatch) supersede(ctx context.Context, tx *ent.Tx) error {
	var guards []predicate.HcmPerFollowup
	for _, f := range b.fresh {
		if p := f.prior; p != nil {
			guards = append(guards, hcmperfollowup.And(hcmperfollowup.ID(p.ID), hcmperfollowup.Version(p.Version)))
		}
	}
	if len(guards) == 0 {
		return nil
	}
	return b.retire(ctx, tx, guards)
}

// retire 原行恰好替代一次，否则整单回滚。
func (b followupBatch) retire(ctx context.Context, tx *ent.Tx, guards []predicate.HcmPerFollowup) error {
	n, err := tx.HcmPerFollowup.Update().Where(hcmperfollowup.TenantID(b.request.Source.TenantID), hcmperfollowup.SupersededAtIsNil(),
		hcmperfollowup.Or(guards...)).SetSupersededAt(b.request.At).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	if n != len(guards) {
		return roles.ErrConflict
	}
	return nil
}
