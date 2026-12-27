// 本人工作台的动作受当前入口、实际填写人和原单步骤同时限制。
package server_test

import (
	"errors"
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0063EntryAccess 即便业务动作已获准，本次只读也不能显示填写，旧入口不能回读。
func TestPER0063EntryAccess(t *testing.T) {
	a, _, _ := entry0037(t, false)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	q := self0035(t, a, d)
	writer := fmt.Sprintf("registration:%d:user:%d", q.Access.RegistrationID, q.Access.UserID)
	d = db.HcmPerDocket.UpdateOne(d).SetStage("FILL").SetFillMode("SELF").SetWriterRef(writer).SetAllowedFields([]byte(`["phone"]`)).AddVersion(1).SaveX(ctx)
	q.Page.Version = d.Version
	a.right0063(t, q, true)
	// 同一账户和原单在不同生效入口下分别投影。
	q.Access = db.HcmPerEntryAccess.UpdateOne(q.Access).SetState("READ_ONLY").AddVersion(1).SaveX(ctx)
	a.right0063(t, q, false)
	for _, state := range []string{"PENDING", "INVALID", "CANCELLED"} {
		q.Access = db.HcmPerEntryAccess.UpdateOne(q.Access).SetState(state).AddVersion(1).SaveX(ctx)
		a.denied0063(t, q)
	}
}

// right0063 只读时不能暴露任何待填字段或动作。
func (a *approvalEnv) right0063(t *testing.T, q data.EntryReader, editable bool) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		v, err := q.Read(ctx, tx, data.SelfDetails{})
		if err == nil && ((len(v.Actions) > 0) != editable || (len(v.Writable) > 0) != editable) {
			t.Fatal("入口与动作不符")
		}
		return err
	}).Err)
}

// denied0063 不区分失效、未激活、原单归属和账号错误。
func (a *approvalEnv) denied0063(t *testing.T, q data.EntryReader) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	got := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		_, err := q.Read(ctx, tx, data.SelfDetails{})
		return err
	})
	if !errors.Is(got.Err, roles.ErrNotFound) {
		t.Fatal("过期或错配入口仍返回资料", got.Err)
	}
}

// TestPER0063Writer 在登记与原单都存在时，另一名实际填写人也不能沿用此单。
func TestPER0063Writer(t *testing.T) {
	a, _, _ := entry0037(t, false)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	d = db.HcmPerDocket.UpdateOne(d).SetStage("FILL").SetFillMode("SELF").SetWriterRef("someone-else").SetAllowedFields([]byte(`["phone"]`)).AddVersion(1).SaveX(ctx)
	a.denied0063(t, self0035(t, a, d))
}
