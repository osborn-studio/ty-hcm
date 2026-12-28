// 名册页已在人员锁下，查阅与本页共用一次提交，不能在办理事务内再开事务。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReadRosterNote 仅在名册获权工作上复核原版、原命令、用途和访问凭据。调用方须在提交成功后才交付。
func ReadRosterNote(ctx context.Context, tx *ent.Tx, w WorkNotes, q NoteRead) ([]byte, error) {
	r, a := w.Store, w.Store.Session
	if tx == nil || r.Keys == nil || r.Authorize == nil || q.Binding < 1 || a.UserID < 1 || a.BookID < 1 || a.MembershipID < 1 {
		return nil, roles.ErrForbidden
	}
	ref, err := q.lookup(ctx, tx.Client(), int64(a.TenantID))
	if err != nil || w.bound(ctx, tx, q, ref) != nil {
		return nil, roles.ErrForbidden
	}
	// 此时已持当前企业、账号与工作授权的锁，避免反向再次申请账号锁。
	request := SecretRead{Ref: ref, Book: a.BookID, Scope: q.scope(), User: int64(a.UserID), Binding: q.Binding, Purpose: "DETAIL"}
	scope, err := r.Authorize(ctx, tx, request)
	if err != nil || !digestCode.MatchString(scope) {
		return nil, roles.ErrForbidden
	}
	row, err := ref.lock(ctx, tx)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	return r.rosterNote(ctx, tx, delivery{request: request, row: row, scope: scope})
}

// rosterNote 先核期限，再验密文并记查阅。失败不得向页面传递解密后的资料。
func (r SecretRepo) rosterNote(ctx context.Context, tx *ent.Tx, d delivery) ([]byte, error) {
	use, err := r.Uses.current(ctx, tx, d.request)
	if err != nil || !usable(use) {
		return nil, roles.ErrForbidden
	}
	return r.rosterValue(ctx, tx, d, use)
}

// rosterValue 在名册事务内按已核使用期解密并登记，记录失败不交付。
func (r SecretRepo) rosterValue(ctx context.Context, tx *ent.Tx, d delivery, use *ent.HcmPerRetention) ([]byte, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return nil, errSecretFault
	}
	body, err := r.Keys.verify(d.row)
	if err != nil {
		return nil, errSecretFault
	}
	// 事务由名册入口统一提交，外层提交失败不能交付任何结果。
	if d.grant(ctx, tx) != nil || !usable(use) || perlog.Record(ctx, "OK", nil) != nil {
		clear(body)
		return nil, errSecretFault
	}
	return body, nil
}
