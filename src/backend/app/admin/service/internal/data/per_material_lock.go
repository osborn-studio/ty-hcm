// 仅自管的资料事务从这里进入。审批决定、归属和复制一律沿用调用方已取得的锁。
package data

import (
	"context"
	"slices"

	"github.com/tx7do/go-crud/viewer"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// materialTarget 只用于发现依赖。锁后业务守卫仍须重新核可见范围和资格。
type materialTarget struct {
	tenant, book  int64  // 所选账套。
	user, binding int64  // 请求账号与绑定。
	root, person  int64  // 业务原单与人员。
	revision      int64  // 识别任务关联的修订，由库内关系反查原单。
	secret        int64  // 普通查看的原密文。
	use           string // 具体使用事项。
}

// viewTarget 授准、续传、展示和失败结论使用相同账号及原单。
func viewTarget(q per.ViewRoute) materialTarget {
	return materialTarget{tenant: q.Tenant, book: q.Book, user: q.User, binding: q.Binding, root: q.Case}
}

// materialKeys 每笔事务独立保留第一次发现的身份、委托和归属版本。
type materialKeys struct {
	target   materialTarget    // 本次已核的定位。
	actor    roles.Actor       // 登录会话提供，禁止从请求体推断。
	scope    *PERApprovalScope // 复用原单、别名、历次经办和审批的统一锁序。
	versions [][2]int64        // 关联版本，顺序稳定。
}

// lockRequest 账号、企业、账套和原单全部就绪后才可进入授权回调。
func (r SecretRepo) lockRequest(ctx context.Context, tx *ent.Tx, q materialTarget) error {
	a := r.Session
	if q.tenant != int64(a.TenantID) || q.book != a.BookID || q.user != int64(a.UserID) || a.MembershipID == 0 || q.book <= 0 {
		return errSecret
	}
	// 服务端上下文中已有的人员身份不能被另一账号替换。
	if v, ok := viewer.FromContext(ctx); ok && v.UserID() != 0 && (v.UserID() != uint64(a.UserID) || v.TenantID() != uint64(a.TenantID)) {
		return errSecret
	}
	keys := materialKeys{target: q, actor: a}
	if _, err := roles.LockPersonnel(ctx, tx, a, roles.AccountOperation{Related: keys.discover}); err != nil {
		return err
	}
	return keys.lockScope(ctx, tx)
}

// lockScope 统一在企业锁后进入业务锁，决不能在回调内反向取账号锁。
func (keys *materialKeys) lockScope(ctx context.Context, tx *ent.Tx) error {
	q := keys.target
	if _, err := tx.HcmBook.Query().Where(b.TenantID(q.tenant), b.ID(q.book)).ForUpdate().Only(ctx); err != nil {
		return err
	}
	ok, err := keys.scope.Lock(ctx, tx)
	if err != nil {
		return err
	}
	if !ok {
		return roles.ErrWorkSetChanged
	}
	return nil
}

// discover 在企业锁前后均从空集合开始，换绑或换原单即整笔放弃。
func (k *materialKeys) discover(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	next := materialKeys{target: k.target, actor: k.actor}
	ids, err := next.accounts(ctx, tx)
	if err != nil {
		return nil, err
	}
	if k.scope != nil && (k.scope.Case != next.scope.Case || !k.scope.SameKeys(*next.scope) || !slices.Equal(k.versions, next.versions)) {
		return nil, roles.ErrWorkSetChanged
	}
	k.scope, k.versions = next.scope, next.versions
	return ids, nil
}

// accounts 复用第 2 批批量查询，另收齐当前受托人可能选择的委托双方。
func (k *materialKeys) accounts(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	q := k.target
	k.scope = &PERApprovalScope{Tenant: q.tenant, Book: q.book, Case: q.root}
	if q.revision != 0 {
		if err := k.revisionScope(ctx, tx); err != nil {
			return nil, err
		}
	}
	if q.secret != 0 {
		if err := k.readScope(ctx, tx); err != nil {
			return nil, err
		}
	}
	return k.subjects(ctx, tx)
}

// subjects 逐类批量发现原单与授权账号。
func (k *materialKeys) subjects(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	if k.scope.Case > 0 {
		if err := k.scope.discover(ctx, tx); err != nil {
			return nil, err
		}
	}
	if k.target.person > 0 {
		k.scope.people = append(k.scope.people, k.target.person)
	}
	// 原单上的员工、委托双方和异动关联人员一并参与锁前后查键。
	if err := k.delegates(ctx, tx); err != nil {
		return nil, err
	}
	if err := k.scope.termAccounts(ctx, tx); err != nil {
		return nil, err
	}
	return k.scope.accounts(ctx, tx)
}

// readScope 依本账套的实际用途取原单，不采信客户端关联。
func (k *materialKeys) readScope(ctx context.Context, tx *ent.Tx) error {
	q := k.target
	row, err := tx.HcmPerRetention.Query().Where(u.TenantID(q.tenant), u.BookID(q.book), u.SecretID(q.secret), u.ScopeKey(q.use)).Only(ctx)
	if err != nil {
		return err
	}
	if row.CaseID != nil {
		k.scope.Case = *row.CaseID
	}
	// 用途锁定业务原单，密文的当前归属另决定人员根。
	value, err := tx.HcmPerSecret.Query().Where(s.TenantID(q.tenant), s.ID(q.secret)).Select(s.FieldID, s.FieldVersion, s.FieldPersonID).Only(ctx)
	if err != nil {
		return err
	}
	if value.PersonID != nil {
		k.target.person = *value.PersonID
	}
	k.versions = append(k.versions, [2]int64{row.ID, row.Version}, [2]int64{value.ID, value.Version})
	return nil
}

// delegates 任务池未落最终获胜来源时，仍须把可能的委托人锁在企业之前。
func (k *materialKeys) delegates(ctx context.Context, tx *ent.Tx) error {
	q := k.target
	k.scope.members = append(k.scope.members, k.actor.MembershipID)
	k.scope.bindings = append(k.scope.bindings, q.binding)
	rows, err := tx.HcmDelegation.Query().Where(d.TenantID(q.tenant), d.BookID(q.book), d.DelegateMemberID(int64(k.actor.MembershipID))).
		Order(d.ByID()).Select(d.FieldID, d.FieldVersion, d.FieldPrincipalBindingID, d.FieldDelegateBindingID).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		k.versions = append(k.versions, [2]int64{row.ID, row.Version})
		k.scope.bindings = append(k.scope.bindings, row.PrincipalBindingID, row.DelegateBindingID)
	}
	return nil
}

// revisionScope 锁前锁后读取同一企业和账套的来源，不相信外部声称的原单。
func (k *materialKeys) revisionScope(ctx context.Context, tx *ent.Tx) error {
	q := k.target
	row, err := tx.HcmRevision.Query().Where(r.TenantID(q.tenant), r.BookID(q.book), r.ID(q.revision)).
		Select(r.FieldID, r.FieldCaseID, r.FieldVersion).Only(ctx)
	if err != nil || row.CaseID <= 0 {
		return errSecret
	}
	k.scope.Case = row.CaseID
	k.versions = append(k.versions, [2]int64{row.ID, row.Version})
	return nil
}
