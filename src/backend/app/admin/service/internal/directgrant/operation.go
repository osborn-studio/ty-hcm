package directgrant

import (
	"cmp"
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
	"strings"
	"time"
	"unicode/utf8"
)

// apply 不允许把无法识别的操作当成新授权。
func (c *change) apply(ctx context.Context, tx *ent.Tx) (*ent.HcmDirectGrant, error) {
	q := c.input
	if int64(q.UserId) != c.Target || q.UserId == 0 || strings.TrimSpace(q.Reason) == "" || utf8.RuneCountInString(q.Reason) > 500 {
		return nil, roles.ErrInvalid
	}
	if q.UserId == c.Actor.UserID || !c.Actor.Admin {
		return nil, roles.ErrForbidden
	}
	if q.Action == "REVOKE" {
		return c.revoke(ctx, tx)
	}
	return c.open(ctx, tx)
}

// open 明确区分新授权与显式拒绝。
func (c *change) open(ctx context.Context, tx *ent.Tx) (*ent.HcmDirectGrant, error) {
	q := c.input
	if q.RecordId != 0 || q.RecordVersion != 0 || q.Action != "GRANT" && q.Action != "DENY" {
		return nil, roles.ErrInvalid
	}
	if q.Action == "DENY" {
		c.effect = "DENY"
	}
	// 原请求仅能引用核准目录中的对象。
	c.item, c.obj = c.resolve(q.ItemId, q.ObjectId)
	if c.obj.ID == "" {
		return nil, roles.ErrForbidden
	}
	if err := c.window(); err != nil {
		return nil, err
	}
	return c.place(ctx, tx)
}

// revoke 使用原件和预期版本，不接受替换事项、时间或范围。
func (c *change) revoke(ctx context.Context, tx *ent.Tx) (*ent.HcmDirectGrant, error) {
	q := c.input
	if q.RecordId <= 0 || q.RecordVersion <= 0 || q.ItemId != "" || q.ObjectId != "" || q.Until != "" || q.DateFrom != "" || q.DateTo != "" {
		return nil, roles.ErrInvalid
	}
	for _, r := range c.Records {
		if r.ID != q.RecordId {
			continue
		}
		if r.Version != q.RecordVersion || r.RevokedAt != nil && !c.Now.Before(*r.RevokedAt) || !c.Now.Before(r.ValidUntil) {
			return nil, roles.ErrConflict
		}
		// 旧目录已下架时仍能按原件撤回。
		c.item, c.obj = c.resolve(r.ItemID, r.ObjectID)
		c.effect = r.Effect
		c.item.Name = cmp.Or(c.item.Name, r.ItemID)
		c.obj.Name = cmp.Or(c.obj.Name, r.ObjectID)
		return c.close(ctx, tx, r)
	}
	return nil, roles.ErrForbidden
}

// revokeAt 可以提前结束预约，不能通过撤销操作延长旧权限。
func (c change) revokeAt(d *ent.HcmDirectGrant) (time.Time, error) {
	at := c.Now
	if c.input.From != "" {
		stamp, err := time.Parse(time.RFC3339Nano, c.input.From)
		if err != nil || !stamp.After(c.Now) || !stamp.Before(d.ValidUntil) {
			return time.Time{}, roles.ErrInvalid
		}
		at = stamp
	}
	if d.RevokedAt != nil && !at.Before(*d.RevokedAt) {
		return time.Time{}, roles.ErrConflict
	}
	return at, nil
}

// close 只撤回当前选账和人员绑定内的指定记录。
func (c change) close(ctx context.Context, tx *ent.Tx, d *ent.HcmDirectGrant) (*ent.HcmDirectGrant, error) {
	at, err := c.revokeAt(d)
	if err != nil {
		return nil, err
	}
	q := c.input
	row, err := tx.HcmDirectGrant.UpdateOneID(q.RecordId).Where(hcmdirectgrant.Version(q.RecordVersion), hcmdirectgrant.TenantID(int64(c.Actor.TenantID)),
		hcmdirectgrant.BookID(c.Actor.BookID), hcmdirectgrant.UserID(c.Target), hcmdirectgrant.MembershipID(c.Membership), hcmdirectgrant.BindingID(c.Binding),
		hcmdirectgrant.Or(hcmdirectgrant.RevokedAtIsNil(), hcmdirectgrant.RevokedAtGT(at))).
		AddVersion(1).SetRevokedAt(at).SetRevokedBy(int64(c.Actor.UserID)).SetRevokeReason(q.Reason).Save(ctx)
	// 已被他人撤换的版本不能再触发来源变更。
	if ent.IsNotFound(err) {
		return nil, roles.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	end := grantbasis.Ending{Tenant: row.TenantID, Kind: grantbasis.Direct, Rows: []int64{row.ID}, At: at}
	return row, end.Close(ctx, tx)
}

// impact 统计该成员在同一账套仍在途的事项，审批节点再按当前规则筛选。
func (c change) impact(ctx context.Context, tx *ent.Tx, row *ent.HcmDirectGrant) (*api.DirectImpact, error) {
	tasks := tx.HcmTask.Query().Where(hcmtask.TenantID(int64(c.Actor.TenantID)), hcmtask.BookID(c.Actor.BookID), hcmtask.StateIn("OPEN", "BLOCKED"),
		hcmtask.Or(hcmtask.PrincipalMemberID(c.Membership), hcmtask.And(hcmtask.AssigneeMemberID(c.Membership), hcmtask.AssigneeBindingID(c.Binding))))
	if row.NodeCode != nil {
		tasks.Where(hcmtask.NodeCode(*row.NodeCode))
	}
	n, err := tasks.Count(ctx)
	if err != nil {
		return nil, err
	}
	// 只回传原办理人已可见的范围与数量。没有写入授权行的新增只能存为待核。
	q := c.input
	out := &api.DirectImpact{Action: q.Action, ItemName: c.item.Name, ObjectName: c.obj.Name, From: q.From,
		Until: stamp(row.ValidUntil), Affected: 1, Tasks: int64(n), Effect: c.effect, Pending: row.ID == 0}
	if q.Action == "REVOKE" {
		out.From = q.From
	}
	return out, nil
}
