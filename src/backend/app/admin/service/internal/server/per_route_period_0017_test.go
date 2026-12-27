// 同店换岗只核原店，期间覆盖与受阻登记仍要独立查验。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0017SameStoreBlock 批准后增加双人核准的原公司期间锁。没有第二家门店也要完整登记受阻。
func TestPER0017SameStoreBlock(t *testing.T) {
	sameStoreBlock0017(t, "TRANSFER")
}

// sameStoreBlock0017 对同店调动分别验证专用锁和覆盖所有异动的锁。
func sameStoreBlock0017(t *testing.T, code string) {
	t.Helper()
	a, _ := readyRoute15(t)
	a.transferGrant(t, a.account, "transfer_execute", "a")
	draft, d := (storeRoute15{"TRANSFER", true}).register(t, a)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	out = approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.GetX(ctx, d.RevisionID)
	// 此前无锁，不能凭空申报受阻。
	a.checker.call(t, approvalPath+"preview", entryAction(out, "BLOCK"), 409)
	c := &closing0017{termEnv: a.termEnv, row: row}
	c.lockBusiness(t, code, a.day)
	a.checker.call(t, approvalPath+"preview", entryAction(out, "DISPATCH"), 409)
	q := entryAction(out, "BLOCK")
	b := approvalConfirm(t, a.checker, q)
	a.checker.call(t, approvalPath+"change", q, 200)
	c.blocked(t, b)
	if db.HcmPerDocket.GetX(ctx, d.ID).OtherOrgID != nil {
		t.Fatal("受阻写入了虚构接收店")
	}
}

// moveLock15 授权来源、原公司和异动日期均用实际批准的原件。
func (a *transferEnv) moveLock15(t *testing.T, row *ent.HcmRevision, company string) {
	t.Helper()
	c := &closing0017{termEnv: a.termEnv, row: row}
	c.companyLock0017(t, company, "TRANSFER", a.day)
}
