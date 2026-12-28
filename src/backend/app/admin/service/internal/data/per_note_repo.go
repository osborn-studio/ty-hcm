// 备注在原办理事务按工作逐版密封。详情独立查阅只在原授权复核、期限检查和审计提交后交付。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmpernote"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// WorkNotes 只接收已装配企业密钥和获权工作守卫的原仓储。
type WorkNotes struct {
	Store SecretRepo // 与原件和资料服务共用的实际登录会话
}

// NoteRead 已按当前工作和观察日定位的唯一备注版，不接受页面传入的密文编号。
type NoteRead struct {
	Employment int64 // 获权工作
	Edition    int64 // 该工作的历史版本
	Binding    int64 // 本次实际读取人绑定
}

// scope 用原命令结果绑定同一工作的同一版，不允许跨人或跨工作复用旧密文。
func (q NoteRead) scope() string {
	return fmt.Sprintf("EMPLOYMENT:%d:%d", q.Employment, q.Edition)
}

// Seal 由名册在同一次实名锁和工作权限检查后调用，命令、密文和备注共同提交。
func (w WorkNotes) Seal(ctx context.Context, tx *ent.Tx, cmd int64, v perstore.WorkNoteVersion) (int64, error) {
	if tx == nil || v.Cleared || v.Legacy || v.Unavailable || v.Value == "" || v.Employment < 1 || v.Edition < 1 || cmd < 1 {
		return 0, roles.ErrForbidden
	}
	day, err := time.Parse(time.DateOnly, v.On)
	if err != nil {
		return 0, roles.ErrInvalid
	}
	q := NoteRead{Employment: v.Employment, Edition: v.Edition}
	u, err := w.use(ctx, tx, q, cmd)
	if err != nil {
		return 0, err
	}
	// 不得将历史视图的工作改作当前使用，也不为备注生成原单。
	ok, err := tx.HcmPerEmployment.Query().Where(e.ID(v.Employment), e.TenantID(u.Tenant), e.ValidFromLTE(day), e.Or(e.ValidUntilIsNil(), e.ValidUntilGT(day))).Exist(ctx)
	if err != nil || !ok {
		return 0, roles.ErrForbidden
	}
	value := []byte(v.Value)
	defer clear(value)
	ref, err := w.Store.Write(ctx, tx, SecretWrite{Use: u, Item: "NOTE", Plain: value})
	return ref.ID, err
}

// use 只取服务器生成的工作命令、真实雇主与人员主键。原登记或姓名不能当作正式工作。
func (w WorkNotes) use(ctx context.Context, tx *ent.Tx, q NoteRead, cmd int64) (SecretUse, error) {
	a := w.Store.Session
	u := SecretUse{Tenant: int64(a.TenantID), Book: a.BookID, Command: cmd, Scope: q.scope(), Employment: q.Employment}
	object := fmt.Sprintf("EMPLOYMENT:%d", q.Employment)
	_, err := tx.HcmCommand.Query().Where(c.ID(cmd), c.TenantID(u.Tenant), c.BookID(u.Book), c.ActionCode("PER_NOTE"), c.ObjectKey(object), c.Outcome("COMPLETED"), c.ResultRef(u.Scope)).Only(ctx)
	if err != nil {
		return SecretUse{}, roles.ErrForbidden
	}
	// 资料归属取当前事务的工作对应人，不采信请求正文中的归属。
	job, err := tx.HcmPerEmployment.Query().Where(e.ID(q.Employment), e.TenantID(u.Tenant)).Select(e.FieldPersonID, e.FieldEmployerKey).Only(ctx)
	if err != nil {
		return SecretUse{}, roles.ErrForbidden
	}
	person, err := tx.HcmPerPerson.Query().Where(p.ID(job.PersonID), p.TenantID(u.Tenant)).Select(p.FieldPersonKey).Only(ctx)
	if err != nil {
		return SecretUse{}, roles.ErrForbidden
	}
	u.Company, u.Subject, u.Person = job.EmployerKey, person.PersonKey, job.PersonID
	return u, nil
}

// Read 仅取已选版本。权限回调不得用首次加载的名单代替当前工作、门店和字段核权。
func (w WorkNotes) Read(ctx context.Context, q NoteRead) ([]byte, error) {
	r := w.Store
	if r.DB == nil || r.Authorize == nil || q.Binding < 1 || q.Employment < 1 || q.Edition < 1 {
		return nil, roles.ErrForbidden
	}
	ref, err := q.lookup(ctx, r.DB, int64(r.Session.TenantID))
	if err != nil {
		return nil, roles.ErrForbidden
	}
	// 先定位不含原文的引用。事务内重新确认命令、版本和实际读者的全部授权。
	r.Authorize = func(ctx context.Context, tx *ent.Tx, read SecretRead) (string, error) {
		if err := w.bound(ctx, tx, q, read.Ref); err != nil {
			return "", err
		}
		return w.Store.Authorize(ctx, tx, read)
	}
	return r.Read(ctx, SecretRead{Ref: ref, Book: r.Session.BookID, Scope: q.scope(), User: int64(r.Session.UserID), Binding: q.Binding, Purpose: "DETAIL"})
}

// lookup 只读取引用，不从人员原备注或其他公司补值。
func (q NoteRead) lookup(ctx context.Context, db *ent.Client, tenant int64) (SecretRef, error) {
	row, err := q.version(ctx, db, tenant)
	if err != nil {
		return SecretRef{}, err
	}
	v, err := db.HcmPerSecret.Query().Where(s.TenantID(tenant), s.ID(*row.SecretID), s.CommandID(row.CommandID), s.Item("NOTE")).
		Select(s.FieldID, s.FieldTenantID, s.FieldUID, s.FieldItem, s.FieldVersion).Only(ctx)
	if err != nil {
		return SecretRef{}, roles.ErrForbidden
	}
	return reference(v), nil
}

// version 清空和未知归属都不准回退到其他非空版。
func (q NoteRead) version(ctx context.Context, db *ent.Client, tenant int64) (*ent.HcmPerNote, error) {
	return db.HcmPerNote.Query().Where(n.TenantID(tenant), n.EmploymentID(q.Employment), n.Edition(q.Edition), n.Cleared(false), n.SecretIDNotNil()).
		Select(n.FieldSecretID, n.FieldCommandID).Only(ctx)
}

// bound 锁后核实资料仍属于同一人、同一版和原命令，当前密文版本及撤用状态由资料服务核实。
func (w WorkNotes) bound(ctx context.Context, tx *ent.Tx, q NoteRead, ref SecretRef) error {
	row, err := q.version(ctx, tx.Client(), ref.Tenant)
	if err != nil || *row.SecretID != ref.ID {
		return roles.ErrForbidden
	}
	u, err := w.use(ctx, tx, q, row.CommandID)
	if err != nil {
		return err
	}
	ok, err := tx.HcmPerSecret.Query().Where(s.TenantID(u.Tenant), s.ID(ref.ID), s.CommandID(u.Command), s.PersonID(u.Person), s.CaseIDIsNil(), s.Item("NOTE")).Exist(ctx)
	if err != nil || !ok {
		return roles.ErrForbidden
	}
	return nil
}
