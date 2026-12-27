// 两份档案的原证件号码须分别取得查阅凭证，按不可更换的原主记账。
package data

import (
	"context"
	"crypto/rand"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// RecordIdentityView 来自当前账号范围、锁内核准授权和双方现时原件。
type RecordIdentityView struct {
	Store  SecretRepo            // 同企业资料仓储
	Route  per.ViewRoute         // 实际用户、本次修订及当前任务
	Scope  string                // 双方核准许可和绑定版本
	Digest string                // 实际核对的原号集合
	Sides  [2]*ent.HcmPerProfile // 各侧可读的有效资料行
}

// RecordIdentityRead 只在获权的当次展示中返回明文与随机键，不作业务快照。
type RecordIdentityRead struct {
	Number string // 可展示原号
	Key    string // 本次查阅回执
}

// secrets 批量锁定当前原号，再按实际使用和计期复核。
func (a RecordIdentityView) secrets(ctx context.Context, tx *ent.Tx) ([]*ent.HcmPerSecret, error) {
	if !a.Route.Valid() || !digestCode.MatchString(a.Scope) || !digestCode.MatchString(a.Digest) || a.Store.Keys == nil || a.Store.Keys.tenant != a.Route.Tenant {
		return nil, roles.ErrForbidden
	}
	ids := a.references()
	if len(ids) == 0 {
		return nil, roles.ErrForbidden
	}
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(a.Route.Tenant), s.IDIn(ids...), s.Item("ID"), s.EraseState("OPEN"), s.PurgedAtIsNil(), s.CipherNotNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	// 不允许丢失资料时忽略一侧，或以同一密文充当两份。
	if len(rows) != len(ids) {
		return nil, roles.ErrForbidden
	}
	return rows, a.requireUsage(ctx, tx, rows)
}

// requireUsage 在同一事务中一次核实双方所有当前使用情况。
func (a RecordIdentityView) requireUsage(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSecret) error {
	links := make([]SecretLink, len(rows))
	for i, r := range rows {
		links[i] = reference(r).Freeze()
	}
	_, err := a.Store.Uses.readable(ctx, tx, links)
	return err
}

// references 资料版本与人必须匹配业务锁中所见。
func (a RecordIdentityView) references() []int64 {
	var ids []int64
	for _, p := range a.Sides {
		if p == nil {
			continue
		}
		if p.TenantID != a.Route.Tenant || p.FieldCode != "ID" || p.ActiveUntil != nil || p.SecretID == nil {
			return nil
		}
		ids = append(ids, *p.SecretID)
	}
	return ids
}

// index 只认密文原主，不能用根归属替代。
func (a RecordIdentityView) index(r *ent.HcmPerSecret) int {
	for i, p := range a.Sides {
		if p != nil && *p.SecretID == r.ID && viewID(r.PersonID, p.PersonID) {
			return i
		}
	}
	return -1
}

// View 批量登记授准后才向事务调用方返回两个原号；传输中断不能当作已展示。
func (a RecordIdentityView) View(ctx context.Context, tx *ent.Tx) ([2]RecordIdentityRead, error) {
	var empty [2]RecordIdentityRead
	rows, err := a.secrets(ctx, tx)
	if err != nil {
		return empty, err
	}
	// 只登记已经核实且属于两方实际资料的授准。
	return a.render(ctx, tx, rows)
}

// render 缺少任一授权时丢弃全部输出。
func (a RecordIdentityView) render(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSecret) ([2]RecordIdentityRead, error) {
	var empty, out [2]RecordIdentityRead
	var grants []*ent.HcmPerViewLogCreate
	for _, row := range rows {
		i := a.index(row)
		if i < 0 {
			return empty, roles.ErrForbidden
		}
		raw, err := a.Store.Keys.verify(row)
		if err != nil {
			return empty, err
		}
		// 原号不可写进回执、常规详情或错误。
		out[i] = RecordIdentityRead{Number: string(raw), Key: rand.Text()}
		clear(raw)
		grants = append(grants, a.entry(ctx, tx, row, out[i].Key).SetPhase("GRANTED"))
	}
	if err := tx.HcmPerViewLog.CreateBulk(grants...).Exec(ctx); err != nil {
		return empty, err
	}
	return out, nil
}

// entry 核看原号指向本次修订、本人和当前有效批准任务，原密文继续归原主。
func (a RecordIdentityView) entry(ctx context.Context, tx *ent.Tx, row *ent.HcmPerSecret, key string) *ent.HcmPerViewLogCreate {
	r := a.Route
	q := SecretRead{Ref: reference(row), Book: r.Book, User: r.User, Binding: r.Binding, Purpose: r.Purpose}
	d := delivery{request: q, row: row, scope: a.Scope}
	b := d.entry(ctx, tx).SetCaseID(r.Case).SetRevisionID(r.Revision).SetOwnerEpoch(r.OwnerEpoch).
		SetSetDigest(a.Digest).SetReadKey(key)
	if r.Pool > 0 {
		b.SetGeneration(r.Generation).SetPoolID(r.Pool).SetTaskID(r.Task)
	}
	return b
}

// Confirm 预览只检查随机键，正式确认后才封存各项完整返回和已核看两条凭据。
func (a RecordIdentityView) Confirm(ctx context.Context, tx *ent.Tx, keys [2]string, write bool) error {
	rows, err := a.secrets(ctx, tx)
	if err != nil {
		return err
	}
	proof, err := a.granted(ctx, tx, keys)
	if err != nil {
		return err
	}
	var logs []*ent.HcmPerViewLogCreate
	for _, row := range rows {
		i := a.index(row)
		if i < 0 || !a.matches(proof[keys[i]], row) {
			return roles.ErrForbidden
		}
		// 随机键仅原号完整送达后可回传。核过两侧才允许结单。
		logs = append(logs, a.entry(ctx, tx, row, keys[i]).SetPhase("RETURNED"), a.entry(ctx, tx, row, keys[i]).SetPhase("VIEWED"))
	}
	if !write {
		return nil
	}
	return tx.HcmPerViewLog.CreateBulk(logs...).Exec(ctx)
}

// granted 按原任务和读者查回唯一授准，任一键已经关闭或混入其他阶段即不可用于新确认。
func (a RecordIdentityView) granted(ctx context.Context, tx *ent.Tx, keys [2]string) (map[string]*ent.HcmPerViewLog, error) {
	if keys[0] == keys[1] || (a.Sides[0] == nil) != (keys[0] == "") || (a.Sides[1] == nil) != (keys[1] == "") {
		return nil, roles.ErrForbidden
	}
	logs, err := baseViews(tx, a.Route).Where(v.ScopeDigest(a.Scope), v.SetDigest(a.Digest), v.ReadKeyIn(keys[:]...)).
		Order(v.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	// 任一非授准阶段表明该次传输已被处理。
	out := map[string]*ent.HcmPerViewLog{}
	for _, row := range logs {
		if row.Phase != "GRANTED" || out[row.ReadKey] != nil {
			return nil, roles.ErrForbidden
		}
		out[row.ReadKey] = row
	}
	return out, nil
}

// matches 对照当次许可下的原修订、用途和版本，不借其他查看场景的日志。
func (a RecordIdentityView) matches(v *ent.HcmPerViewLog, s *ent.HcmPerSecret) bool {
	r := a.Route
	return v != nil && v.FieldCode == "ID" && v.SecretID == s.ID && viewID(v.PersonID, *s.PersonID) &&
		viewID(v.OwnerEpoch, r.OwnerEpoch) && viewID(v.TaskID, r.Task) && viewID(v.PoolID, r.Pool) && viewID(v.Generation, r.Generation)
}

// CheckAvailability 执行时复核原主、计期与实际用途，不再交付原号。
func (a RecordIdentityView) CheckAvailability(ctx context.Context, tx *ent.Tx) error {
	rows, err := a.secrets(ctx, tx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if a.index(r) < 0 {
			return roles.ErrForbidden
		}
	}
	return nil
}
