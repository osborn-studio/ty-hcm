// 查阅证明一件一键，只按企业、账套和当前来源追加，不修改既有历史。
package data

import (
	"context"
	"errors"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
)

// viewTrace 同一次传输的阶段不可借给另一次。
type viewTrace struct {
	asset int64  // 原件
	key   string // 传输随机键
}

// append 与普通查阅和识别共用 0019 授准字段。
func (f *viewFrame) append(ctx context.Context, p *viewPiece, key, phase string) error {
	r := f.grant.Route
	q := SecretRead{Ref: p.ref, Book: r.Book, Scope: p.file.Scope, User: r.User, Binding: r.Binding, Purpose: r.Purpose}
	d := delivery{request: q, row: p.row, scope: f.scope}
	b := d.entry(ctx, f.Tx).SetRevisionID(r.Revision).SetSetDigest(f.digest).SetAssetID(p.file.ID).SetFieldCode(p.file.Category)
	if r.OwnerEpoch > 0 {
		b.SetOwnerEpoch(r.OwnerEpoch)
	}
	if r.Pool > 0 {
		b.SetGeneration(r.Generation).SetPoolID(r.Pool)
	}
	// 审批任务与同名核对不能互借关联。
	if r.Task > 0 {
		b.SetTaskID(r.Task)
	}
	if r.Review > 0 {
		b.SetReviewID(r.Review)
	}
	return b.SetReadKey(key).SetPhase(phase).Exec(ctx)
}

// baseViews 不依赖请求声称的身份或其他来源残留的读取记录。
func baseViews(tx *ent.Tx, r per.ViewRoute) *ent.HcmPerViewLogQuery {
	return tx.HcmPerViewLog.Query().Where(v.TenantID(r.Tenant), v.BookID(r.Book), v.UserID(r.User), v.BindingID(r.Binding),
		v.Purpose(r.Purpose), v.CaseID(r.Case), v.RevisionID(r.Revision))
}

// lockViewGrant 同一键的完整返回与失败争用同一授准。拿锁后须用新语句重查所有阶段。
// 中断可能已经失权，不能反向再取审批锁。遇到在途事务先拒绝，不持上游锁排队。
func lockViewGrant(ctx context.Context, tx *ent.Tx, r per.ViewRoute, key string) error {
	_, err := baseViews(tx, r).Where(v.ReadKey(key), v.Phase("GRANTED")).
		ForUpdate(sql.WithLockAction(sql.NoWait)).Select(v.FieldID).Only(ctx)
	return err
}

// history 单件回执只读其随机键，同意时批量核实当前集合的所有阶段。
func (f *viewFrame) history(ctx context.Context, key string) (map[viewTrace]string, error) {
	q := baseViews(f.Tx, f.grant.Route).Where(v.ScopeDigest(f.scope), v.SetDigest(f.digest))
	if key != "" {
		if lockViewGrant(ctx, f.Tx, f.grant.Route, key) != nil {
			return nil, errSecret
		}
		q.Where(v.ReadKey(key))
	}
	// 记录只可追加。同意只认闭合的核看证据，不锁与本次无关的在途传输。
	rows, err := q.Order(v.ByID()).All(ctx)
	if err != nil {
		return nil, errSecretFault
	}
	return f.stages(rows)
}

// stages 不接受乱序、混件或没有本次授准的回执。
func (f *viewFrame) stages(rows []*ent.HcmPerViewLog) (map[viewTrace]string, error) {
	seen := make(map[viewTrace]string)
	for _, row := range rows {
		if !f.matches(row) {
			return nil, errSecret
		}
		trace := viewTrace{*row.AssetID, row.ReadKey}
		if !advanceView(seen[trace], row.Phase) {
			return nil, errSecret
		}
		seen[trace] = row.Phase
	}
	return seen, nil
}

// advanceView 只有完整传送后才受理展示，失败和已看均是终点。
func advanceView(previous, next string) bool {
	return previous == "" && next == "GRANTED" || previous == "GRANTED" && (next == "RETURNED" || next == "FAILED") ||
		previous == "RETURNED" && next == "VIEWED"
}

// sameView 传输完成、展示或失败只能追加到本任务和本代记录。
func sameView(row *ent.HcmPerViewLog, r per.ViewRoute) bool {
	return row.AssetID != nil && row.ReadKey != "" && viewID(row.TaskID, r.Task) && viewID(row.ReviewID, r.Review) &&
		viewID(row.PoolID, r.Pool) && viewID(row.OwnerEpoch, r.OwnerEpoch) && viewID(row.Generation, r.Generation)
}

// matches 以实际行依据核对关联，不能只信任摘要。
func (f *viewFrame) matches(row *ent.HcmPerViewLog) bool {
	if !sameView(row, f.grant.Route) {
		return false
	}
	for _, p := range f.pieces {
		if *row.AssetID == p.file.ID && row.SecretID == p.file.Secret && row.FieldCode == p.file.Category {
			return (p.row.PersonID == nil && row.PersonID == nil) || (p.row.PersonID != nil && viewID(row.PersonID, *p.row.PersonID))
		}
	}
	return false
}

// ViewID 缺失的非适用关联必须保持为空，供锁内凭据回查复用。
func ViewID[T int32 | int64](value *T, want T) bool { return viewID(value, want) }

// viewID 缺失的非适用关联必须保持为空。
func viewID[T int32 | int64](value *T, want T) bool {
	return want == 0 && value == nil || want > 0 && value != nil && *value == want
}

// complete 按不同原件计数，同一面重复打开不能补另一面。
func (f *viewFrame) complete(seen map[viewTrace]string) error {
	viewed := make(map[int64]bool)
	for trace, state := range seen {
		if state == "VIEWED" {
			viewed[trace.asset] = true
		}
	}
	if len(viewed) != len(f.pieces) {
		return errSecret
	}
	return nil
}

// Continue 重新核对整套原件和本次已提交的授准，只给传输方最早停止时刻。
func (r ViewRepo) Continue(ctx context.Context, t per.ViewTicket) (time.Time, error) {
	return r.transition(ctx, t, "")
}

// Returned 仅在传输方确认所有字节已经交付后调用。
func (r ViewRepo) Returned(ctx context.Context, t per.ViewTicket) error {
	_, err := r.transition(ctx, t, "RETURNED")
	return err
}

// Shown 审批核看与逐件核验分别签各自的展示回执，普通预览和同名核对不签发。
func (r ViewRepo) Shown(ctx context.Context, t per.ViewTicket) error {
	switch t.Request.Route.Purpose {
	case "APPROVAL", "VERIFY":
	default:
		return errSecret
	}
	if _, err := r.transition(ctx, t, "VIEWED"); err != nil {
		return errors.Join(ErrViewProof, err)
	}
	return nil
}

// transition 同一事务重取当前集合并核对前一阶段。
func (r ViewRepo) transition(ctx context.Context, t per.ViewTicket, phase string) (time.Time, error) {
	f, p, err := r.begin(ctx, t.Request)
	if err != nil {
		return time.Time{}, err
	}
	defer cleanup.Finish(f.Rollback)
	if !f.canAdvance(ctx, p, t.ReadKey, phase) {
		return time.Time{}, errSecret
	}
	// 每块复核只是只读核验，不补记任何完成阶段。
	if phase == "" {
		return f.until, nil
	}
	if f.append(ctx, p, t.ReadKey, phase) != nil || !f.live(ctx) || f.Commit() != nil {
		return time.Time{}, errSecretFault
	}
	return f.until, nil
}

// canAdvance 续传不能挪用已返回或失败的键。
func (f *viewFrame) canAdvance(ctx context.Context, p *viewPiece, key, phase string) bool {
	if key == "" {
		return false
	}
	seen, err := f.history(ctx, key)
	if err != nil || len(seen) != 1 || !f.live(ctx) {
		return false
	}
	prior := seen[viewTrace{p.file.ID, key}]
	if phase == "" {
		return prior == "GRANTED"
	}
	return advanceView(prior, phase)
}

// Failed 失权后也允许原传输方按原授准追加失败记录，不再读取资料或产生新授权。
func (r ViewRepo) Failed(ctx context.Context, t per.ViewTicket) error {
	q := t.Request
	if r.Store.DB == nil || t.ReadKey == "" || !q.Valid() {
		return errSecret
	}
	tx, err := r.Store.DB.Tx(ctx)
	if err != nil {
		return errSecretFault
	}
	defer cleanup.Finish(tx.Rollback)
	if err = r.Store.lockRequest(ctx, tx, viewTarget(q.Route)); err != nil {
		return errSecret
	}
	// 只复制原授准的同一份依据，不信任中断后的新请求。
	row := abortable(ctx, tx, t)
	if row == nil {
		return errSecret
	}
	if failedView(ctx, tx, row) != nil || tx.Commit() != nil {
		return errSecretFault
	}
	return nil
}

// abortable 锁定同次授准后再查是否已返回，不能以等待锁之前的快照追加中断。
func abortable(ctx context.Context, tx *ent.Tx, t per.ViewTicket) *ent.HcmPerViewLog {
	q := t.Request
	if lockViewGrant(ctx, tx, q.Route, t.ReadKey) != nil {
		return nil
	}
	row, err := baseViews(tx, q.Route).Where(v.ReadKey(t.ReadKey), v.AssetID(q.Asset)).Only(ctx)
	if err != nil || row.Phase != "GRANTED" || row.SetDigest == nil || !sameView(row, q.Route) {
		return nil
	}
	return row
}

// failedView 失败记录带原始上下文，不记录传输错误、文件或地址。
func failedView(ctx context.Context, tx *ent.Tx, row *ent.HcmPerViewLog) error {
	return tx.HcmPerViewLog.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetUserID(row.UserID).
		SetBindingID(row.BindingID).SetPurpose(row.Purpose).SetNillableCaseID(row.CaseID).SetNillablePersonID(row.PersonID).
		SetFieldCode(row.FieldCode).SetSecretID(row.SecretID).SetTraceKey(row.TraceKey).SetScopeDigest(row.ScopeDigest).
		SetNillableRevisionID(row.RevisionID).SetNillableTaskID(row.TaskID).SetNillableGeneration(row.Generation).
		SetNillablePoolID(row.PoolID).SetNillableReviewID(row.ReviewID).SetNillableOwnerEpoch(row.OwnerEpoch).
		SetNillableSetDigest(row.SetDigest).SetNillableAssetID(row.AssetID).SetReadKey(row.ReadKey).SetPhase("FAILED").Exec(ctx)
}
