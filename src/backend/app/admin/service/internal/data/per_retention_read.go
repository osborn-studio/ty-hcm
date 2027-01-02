// 到期暂缓件只能从对应未结事项核看，不能用作新单材料。
package data

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// ReadHeld 原授权复核方必须核准 HOLD/跟进编号，普通查看许可不能替代。
func (r SecretRepo) ReadHeld(ctx context.Context, q SecretRead, item int64) ([]byte, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil || item <= 0 || q.Purpose != "FOLLOWUP" || r.DB == nil || r.Authorize == nil || r.Keys == nil || q.Ref.Tenant != r.Keys.tenant || q.Binding <= 0 || q.Scope == "" {
		return nil, errSecret
	}
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		return nil, secretFailure(ctx, err)
	}
	defer cleanup.Finish(tx.Rollback)
	// 授权摘要及查阅凭据均指向该事项。
	q.Purpose = "HOLD/" + strconv.FormatInt(item, 10)
	body, err := r.heldRead(ctx, tx, q, item)
	if err != nil {
		return nil, secretFailure(ctx, err)
	}
	if perlog.Record(ctx, "OK", nil) != nil {
		clear(body)
		return nil, errSecret
	}
	return body, nil
}

// heldRead 按既有顺序取企业、原单和密文锁，复用验读、查阅凭据与提交边界。
func (r SecretRepo) heldRead(ctx context.Context, tx *ent.Tx, q SecretRead, item int64) ([]byte, error) {
	target := materialTarget{tenant: q.Ref.Tenant, book: q.Book, user: q.User, binding: q.Binding, secret: q.Ref.ID, use: q.Scope}
	if err := r.lockRequest(ctx, tx, target); err != nil {
		return nil, err
	}
	scope, err := r.Authorize(ctx, tx, q)
	if err != nil || !digestCode.MatchString(scope) {
		return nil, secretDenied(err)
	}
	row, err := q.Ref.lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 只对核准的未结事项交付，不更改已撤用途。
	facts := retentionBatch{tenant: q.Ref.Tenant, at: time.Now()}
	use, err := facts.heldTarget(ctx, tx, q, r.Uses)
	if err != nil || !facts.permits(use, item, int64(r.Session.MembershipID)) {
		return nil, errSecret
	}
	return r.deliverHeld(ctx, tx, delivery{request: q, row: row, scope: scope}, use)
}

// deliverHeld 复用普通查阅的密文验证和凭据提交。
func (r SecretRepo) deliverHeld(ctx context.Context, tx *ent.Tx, d delivery, use *ent.HcmPerRetention) ([]byte, error) {
	body, err := r.Keys.verify(d.row)
	if err != nil {
		return nil, errSecretFault
	}
	return d.commit(ctx, tx, use, body)
}

// heldTarget 仅核对原有的单独用途，禁止混件、封底件和来源未核的资料。
func (f *retentionBatch) heldTarget(ctx context.Context, tx *ent.Tx, q SecretRead, g UseGuard) (*ent.HcmPerRetention, error) {
	link := q.Ref.Freeze()
	if g.Scopes == nil || g.Clock == nil {
		return nil, errSecret
	}
	scopes, err := g.Scopes(ctx, tx, []SecretLink{link})
	if err != nil || scopes[link].Mixed || !scopes[link].Covers(link.Item) {
		return nil, errSecret
	}
	rows, err := lockedUses(ctx, tx, f.tenant, []int64{link.ID})
	if err != nil || f.load(ctx, tx, rows) != nil {
		return nil, errSecret
	}
	v := soleReadUse(q, latestUses(rows))
	// 必须已到原定清除日并有明确暂缓，不恢复原用途窗口。
	if v == nil || f.decide(v) != PurgeExpired || v.FromAt.After(f.at) {
		return nil, errSecret
	}
	if v.State != "OPEN" && v.State != "CLOSED" {
		return nil, errSecret
	}
	return v, nil
}

// latestUses 同一份卡拆开后恢复使用时，同一工作会先后有两段用途，只取最后一段。
func latestUses(rows []*ent.HcmPerRetention) []*ent.HcmPerRetention {
	last := map[string]*ent.HcmPerRetention{}
	for _, row := range rows {
		key := strconv.FormatInt(row.BookID, 10) + "/" + row.ScopeKey
		// 先后两段必须首尾不重叠，重叠的都保留，由后续唯一性核对拒绝。
		if old := last[key]; old == nil || old.UseUntil != nil && !old.UseUntil.After(row.FromAt) {
			last[key] = row
		} else if row.UseUntil == nil || row.UseUntil.After(old.FromAt) {
			return rows
		}
	}
	return slices.Collect(maps.Values(last))
}

// permits 当前版、责任人、原事项和有效暂缓必须同时匹配。
func (f *retentionBatch) permits(v *ent.HcmPerRetention, id, member int64) bool {
	if !f.open[v.ID][id] {
		return false
	}
	allowed := false
	for _, item := range f.items {
		if !f.belongs(v, item) {
			continue
		}
		if f.pending[item.ID] {
			return false
		}
		// 只能从对应未完事项取用。
		if item.ID == id && heldOwner(v, item, member) {
			allowed = true
		}
	}
	// 仅给本次单项交付一个独立窗口，绝不持久化或用于复制。
	if allowed {
		v.UseUntil = nil
		v.DueAt = nil
	}
	return allowed
}

// heldOwner 原事项责任和当前版缺一不可。
func heldOwner(v *ent.HcmPerRetention, item *ent.HcmPerFollowup, member int64) bool {
	return item.SupersededAt == nil && item.ClosedAt == nil && item.OwnerMember == member &&
		item.BookID == v.BookID && item.SubjectKey == *v.SubjectKey && item.CompanyKey == *v.CompanyKey &&
		(item.Status == "PENDING" || item.Status == "ACCEPTED")
}
