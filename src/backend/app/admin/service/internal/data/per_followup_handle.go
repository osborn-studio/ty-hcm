// 责任人在锁内把人工事项办结，原记录结论不可再改回。
package data

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperhold"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// FollowupClose 已有版本和状态必须与页面一致，只推进本人无下游的人工项。
type FollowupClose struct {
	Tenant   int64         // 企业
	Book     int64         // 原账
	Followup int64         // 人工事项行号
	Actor    FollowupActor // 当前责任人
	Proof    string        // 本次核实结论的受控依据
	Edition  int64         // 页面所见版次
	Version  int64         // 页面所见并发版本
	At       time.Time     // 办结时刻
}

// valid 拒绝缺身份、缺依据或无法定位的请求。
func (c FollowupClose) valid() bool {
	return c.Tenant > 0 && c.Book > 0 && c.Followup > 0 && c.Actor.valid() && perstore.FollowupRef(c.Proof) && c.Edition > 0 && c.Version > 0 && !c.At.IsZero()
}

// CloseFollowup 复用 0009 企业锁与原版本条件，完成后再次修改只能另追加更正。
func CloseFollowup(ctx context.Context, tx *ent.Tx, c FollowupClose) (*ent.HcmPerFollowup, error) {
	if tx == nil || !c.valid() {
		return nil, roles.ErrInvalid
	}
	if err := lockStaffTenant(ctx, tx, c.Tenant); err != nil {
		return nil, err
	}
	f, err := c.lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	return c.mark(ctx, tx, f)
}

// lock 在原企业锁内按企业、账套与主键锁住指定事项行。
func (c FollowupClose) lock(ctx context.Context, tx *ent.Tx) (*ent.HcmPerFollowup, error) {
	row, err := tx.HcmPerFollowup.Query().Where(hcmperfollowup.TenantID(c.Tenant), hcmperfollowup.BookID(c.Book), hcmperfollowup.ID(c.Followup)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrNotFound
	}
	return row, err
}

// mark 同版次及版本才能办结，已完成或已有下游的项不能再次覆盖。
func (c FollowupClose) mark(ctx context.Context, tx *ent.Tx, f *ent.HcmPerFollowup) (*ent.HcmPerFollowup, error) {
	if f.Edition != c.Edition || f.Version != c.Version || !c.manual(f) || f.SupersededAt != nil {
		return nil, roles.ErrConflict
	}
	update := tx.HcmPerFollowup.Update().Where(hcmperfollowup.ID(f.ID), hcmperfollowup.TenantID(c.Tenant), hcmperfollowup.BookID(c.Book),
		hcmperfollowup.Version(c.Version), hcmperfollowup.Status(f.Status), hcmperfollowup.SupersededAtIsNil())
	n, err := update.SetStatus("CLOSED").SetClosedAt(c.At).SetProofRef(c.Proof).SetUpdatedAt(c.At).AddVersion(1).Save(ctx)
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, roles.ErrConflict
	}
	return c.closedEvidence(ctx, tx, f.ID)
}

// closedEvidence 取条件更新后的实际版本，关闭和证据随同一事务提交。
func (c FollowupClose) closedEvidence(ctx context.Context, tx *ent.Tx, id int64) (*ent.HcmPerFollowup, error) {
	updated, err := tx.HcmPerFollowup.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	// 人工办结与更正后的关闭同样写入不可变证据，关联本次命令和 actor。
	basis := map[string]any{"action": "CLOSE", "proof": c.Proof, "edition": strconv.FormatInt(updated.Edition, 10)}
	proof := dailyProof{item: updated, actor: c.Actor, kind: "MANUAL_CHECK", key: closeProofKey(updated.ID, updated.Edition, c.Proof), basis: basis}
	if err = proof.record(ctx, tx); err != nil {
		return nil, err
	}
	// 同一项可暂缓多份用途，其他日件和更正版各自保留至其实际办结。
	err = tx.HcmPerHold.Update().Where(h.TenantID(c.Tenant), h.FollowupID(updated.ID), h.EndedAtIsNil()).
		SetEndedAt(c.At).SetUpdatedAt(c.At).AddVersion(1).Exec(ctx)
	return updated, err
}

// closeProofKey 按事项、版次和受控依据生成不可撞的固定证据键。
func closeProofKey(followup, edition int64, proof string) string {
	raw := fmt.Sprintf("%d\x00%d\x00%s", followup, edition, proof)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
}

// manual 只有无逐日覆盖、无报到及下游交接的工作待核项可人工核结。
func (c FollowupClose) manual(f *ent.HcmPerFollowup) bool {
	if f.Routing != "MANUAL" || f.ClosedAt != nil {
		return false
	}
	if f.Status == "VERIFY" && (f.FromDay != nil || f.UntilDay != nil || f.ArrivalID != nil || f.HandoffID != nil || f.EmploymentID == nil) {
		return false
	}
	return perstore.ManualCloseAllowed(f.Status, f.Kind, f.ProofRef, c.Proof)
}
