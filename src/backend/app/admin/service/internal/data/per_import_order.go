// 开户和原件共用同一组账号锁、企业锁与业务事务，禁止在开户回调内另启原件事务。
package data

import (
	"context"
	"github.com/tx7do/go-crud/viewer"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ImportOperation 逐组受理只追加开户与分组依赖，签收和归单均在 Run 内完成。
type ImportOperation struct {
	Accounts roles.AccountOperation                                                     // 未附带业务回调的账号与登录名计划
	Run      func(context.Context, *ent.Tx, roles.AccountSnapshot, *ImportSource) error // 同一受控原件事务
}

// TryImport 先持有原件清理互斥，再一次取齐平台锁。提交结果不明不能重试。
func (r UploadRepo) TryImport(ctx context.Context, p UploadPlan, q ImportOperation) roles.WorkAttempt {
	if !r.canIssue(ctx, p) || q.Accounts.Run != nil || q.Accounts.Related == nil || !q.Accounts.Write || q.Run == nil {
		return roles.WorkAttempt{Err: roles.ErrForbidden}
	}
	var result roles.WorkAttempt
	err := r.Store.Jobs.withParts(ctx, p.Tenant, func(c context.Context) error {
		op := q.operation(r, p)
		result = roles.New(r.Store.DB).TryWork(c, r.Store.Session, op)
		return result.Err
	})
	if result.Err == nil && err != nil {
		return roles.WorkAttempt{Err: err, CommitUnknown: true}
	}
	return result
}

// canIssue 选账、经办及密钥簿须与签收原件一致，不能用其他请求的会话。
func (r UploadRepo) canIssue(ctx context.Context, p UploadPlan) bool {
	a := r.Store.Session
	if p.Category != "IMPORT" || !p.valid() || p.Tenant != int64(a.TenantID) || p.Book != a.BookID || p.Member != int64(a.MembershipID) {
		return false
	}
	if v, ok := viewer.FromContext(ctx); ok && v.UserID() != 0 && (v.UserID() != uint64(a.UserID) || v.TenantID() != uint64(a.TenantID)) {
		return false
	}
	return r.Guard != nil && r.Store.DB != nil && r.Store.Keys != nil && r.Store.Keys.tenant == p.Tenant && r.Store.Keys.active["TEMP"] != 0
}

// operation 材料和发单依赖均在锁前、锁后发现，不在企业锁后补取账号锁。
func (q ImportOperation) operation(r UploadRepo, p UploadPlan) roles.AccountOperation {
	op := q.Accounts
	a := r.Store.Session
	keys := materialKeys{actor: a, target: materialTarget{tenant: p.Tenant, book: p.Book, user: int64(a.UserID), binding: p.Binding, root: p.Case, person: p.Person}}
	op.Related = q.related(&keys)
	// 原件资格与当前绑定须在真实业务锁内重验。
	op.Run = func(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		if err := keys.lockScope(ctx, tx); err != nil {
			return err
		}
		if !r.boundUpload(ctx, tx, p) {
			return roles.ErrForbidden
		}
		return q.read(ctx, s, ImportSource{tx: tx, plan: p, repo: r.Store}, r)
	}
	return op
}

// boundUpload 经办人同人换绑也必须回到原件核验，不能沿用先前权限。
func (r UploadRepo) boundUpload(ctx context.Context, tx *ent.Tx, p UploadPlan) bool {
	ok, err := tx.HcmPersonBinding.Query().Where(b.ID(p.Binding), b.UserID(int64(r.Store.Session.UserID)), b.PersonKey(p.Actor), b.EndedAtIsNil()).Exist(ctx)
	return err == nil && ok && r.Guard(ctx, tx, p) == nil
}

// read 每次重新取锁都重读当前物理原件，在业务回调结束后立即释放。
func (q ImportOperation) read(ctx context.Context, s roles.AccountSnapshot, src ImportSource, r UploadRepo) error {
	row, err := r.current(ctx, src.tx, src.plan)
	if err != nil {
		return err
	}
	src.row, src.Ticket = row, ticket(row)
	defer src.release()
	if err = r.unpack(ctx, &src); err != nil {
		// 发单原件失败只返回原拒绝类别，问题清单由预检单独出具。
		if _, ok := err.(rejectedWorkbook); ok {
			return roles.ErrInvalid
		}
		return err
	}
	if err = q.Run(ctx, src.tx, s, &src); err != nil {
		return err
	}
	r.limitCommit(src.tx, row.Deadline)
	return nil
}

// related 资料与开户的发现函数共用同一组材料版本，任何失配都须重新取锁。
func (q ImportOperation) related(keys *materialKeys) func(context.Context, *ent.Tx) ([]uint32, error) {
	return func(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
		ids, err := keys.discover(ctx, tx)
		if err != nil {
			return nil, err
		}
		others, err := q.Accounts.Related(ctx, tx)
		return append(ids, others...), err
	}
}
