// 从已建立草稿开始检查发单事务的回滚边界及公共请求回查。
package server_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0034AtomicIssue 在本事务已建立登记和原单后失败，草稿仍可重新受理。
func TestPER0034AtomicIssue(t *testing.T) {
	a := rosterFixture(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	db.OrgUnit.Create().SetID(4001).SetTenantID(1).SetCode("S1").SetName("一店").SetType("DIVISION").ExecX(ctx)
	installPool0015(t, a.fixture)
	a.reader.call(t, draftPath+"create", draftCreate(), 200)
	f := issueInput(t, a, db.HcmRevision.Query().OnlyX(ctx))
	stopped := errors.New("发单后续步骤回滚")
	if err := f.stop0034(ctx, stopped); !errors.Is(err, stopped) {
		t.Fatal("未到同一事务的后续步骤", err)
	}
	// 命令、在办和原单必须一起消失，只保留原草稿。
	if db.HcmPerDocket.Query().ExistX(ctx) || db.HcmPerRegistration.Query().ExistX(ctx) || db.HcmPerExclusion.Query().ExistX(ctx) ||
		db.HcmPerInvolvement.Query().ExistX(ctx) || db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).ExistX(ctx) ||
		db.HcmRevision.GetX(ctx, f.revision.ID).ApprovalState != "DRAFT" {
		t.Fatal("同事务失败留下发单副作用")
	}
	ensure(t, f.personIssue0034(ctx, true))
	f.receipt0034(t)
}

// stop0034 在正式原单写入之后主动中断调用方事务，不模拟开户成功。
func (f issueInput14) stop0034(ctx context.Context, stop error) error {
	return roles.AttemptTransaction(ctx, f.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		q := f.record14(ctx, tx)
		if _, err := q.Open(ctx, tx); err != nil {
			return err
		}
		return stop
	}).Err
}

// receipt0034 公共重放保护依据已提交的同一命令，同键改内容或对象均拒绝。
func (f issueInput14) receipt0034(t *testing.T) {
	t.Helper()
	db, ctx := f.db, viewer.NewSystemViewerContext(t.Context())
	k := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).OnlyX(ctx)
	req := flow.Request{TenantID: f.actor.TenantID, BookID: f.actor.BookID, ActorKey: k.ActorKey, ActionCode: k.ActionCode, ObjectKey: k.ObjectKey, RequestKey: k.RequestKey, Digest: k.RequestDigest}
	var c perstore.Command
	ensure(t, c.Prior(req, k))
	ensure(t, c.Prior(req, k))
	// 有意改变本次摘要，不能沿用原回执或新建一份登记。
	req.Digest = strings.Repeat("a", 64)
	if err := c.Prior(req, k); err == nil {
		t.Fatal("异义请求取得相同回执")
	}
	if db.HcmPerDocket.Query().CountX(ctx) != 1 || db.HcmPerExclusion.Query().CountX(ctx) != 1 || db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerSeat.Query().ExistX(ctx) {
		t.Fatal("发单重放重复受理或提前占用")
	}
}
