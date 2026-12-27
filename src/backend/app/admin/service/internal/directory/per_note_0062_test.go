// 0062 只使用原备注的密文编号，依赖未接时禁止正文落库。
package directory

import (
	"context"
	"errors"
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernote"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// note62 合成两份工作上的同号版本，仅第一份允许操作。
func note62(t *testing.T) (*ent.Client, *api.PersonnelNoteRequest) {
	ctx, db := data60(t)
	db.HcmPersonBinding.Create().SetID(1).SetUserID(1).SetPersonKey("经办").SetEvidenceRef("合成").SetBoundAt(time.Now().Add(-time.Hour)).ExecX(ctx)
	db.HcmPerNote.CreateBulk(
		db.HcmPerNote.Create().SetTenantID(1).SetMemberID(1).SetBindingID(1).SetActorKey("经办").SetCommandID(10).SetEmploymentID(5).SetEdition(1).SetSecretID(6),
		db.HcmPerNote.Create().SetTenantID(1).SetMemberID(1).SetBindingID(1).SetActorKey("经办").SetCommandID(11).SetEmploymentID(6).SetEdition(1).SetSecretID(7),
	).ExecX(ctx)
	return db, &api.PersonnelNoteRequest{RequestId: "note-62", ExpectedVersion: "1", Clear: true, Confirm: true, UpdateMask: "note"}
}

// apply62 入口实际持有人员锁，已核原工作、主岗、门店和当日写授权。
func apply62(t *testing.T, db *ent.Client, in *api.PersonnelNoteRequest, day string) error {
	t.Helper()
	return writeNote62(t, db, in, noteInput62{day: day})
}

// noteInput62 缺少密钥时继续覆盖拒绝正文与明确清空。
type noteInput62 struct {
	day  string   // 观察日
	seal NoteSeal // 已装配的企业密封器
}

// writeNote62 对新旧测试走相同事务，只有密钥来源不同。
func writeNote62(t *testing.T, db *ent.Client, in *api.PersonnelNoteRequest, input noteInput62) error {
	t.Helper()
	a := roles.Actor{TenantID: 1, UserID: 1, MembershipID: 1, BookID: 2, SelectionEnabled: true, Choice: selectedBook60(2)}
	cmd := &perstore.Command{}
	op := roles.AccountOperation{Write: true}
	op.Run = func(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		w := &workSession{ctx: ctx, command: cmd, Editor: roles.Editor{Actor: a, Tx: tx, AccountSnapshot: s}}
		x := &rosterSession{workSession: w, binding: 1, access: personnelRead{q: policy.Request{Tenant: 1, Actor: "经办", Date: "2028-01-01"}}}
		x.query = &api.PersonnelRosterQuery{Day: input.day, Snapshot: "本次查询"}
		x.snapshot = x.query.Snapshot
		_, err := x.appendWorkNote(in, 5, input.seal)
		return err
	}
	return cmd.Run(t.Context(), roles.New(db), a, op)
}

// TestPER0062StoredClear 同一命令重复确认不增加备注版和事件，不影响同人另一工作。
func TestPER0062StoredClear(t *testing.T) {
	db, in := note62(t)
	for range 2 {
		if err := apply62(t, db, in, "2028-01-01"); err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	// 从库中重新读取已提交备注，核对工作归属及是否留有正文。
	v := db.HcmPerNote.Query().Where(hcmpernote.Edition(2)).OnlyX(ctx)
	if v.EmploymentID != 5 || v.SecretID != nil || !v.Cleared || db.HcmPerNote.Query().CountX(ctx) != 3 ||
		db.HcmEvent.Query().CountX(ctx) != 1 || db.HcmPerChange.Query().CountX(ctx) != 1 {
		t.Fatal("清空未按工作独立追加")
	}
	in.RequestId = "note-62-retry"
	if err := apply62(t, db, in, "2028-01-01"); err == nil {
		t.Fatal("过期前版再次写入")
	}
}

// TestPER0062StoredClosed 历史视图、未接正文密封时受理和事件均不落库。
func TestPER0062StoredClosed(t *testing.T) {
	db, in := note62(t)
	if err := apply62(t, db, in, "2027-12-31"); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("历史写入", err)
	}
	v := "已完成交接"
	in.Note, in.Clear, in.Confirm = &v, false, false
	if err := apply62(t, db, in, "2028-01-01"); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("无密封服务", err)
	}
	if db.HcmCommand.Query().CountX(t.Context()) != 0 || db.HcmPerNote.Query().CountX(t.Context()) != 2 {
		t.Fatal("未回滚")
	}
}
