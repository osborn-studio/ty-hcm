// 送审前取消的仓储联测。旧单经正式发单创建，取消使用入口回收事务，不作为未到确认的空库验收。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	ret "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/roles"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestPER0043PendingReissue 未激活取消后两次点击只生成一单，复用仍禁登的本人专号。
func TestPER0043PendingReissue(t *testing.T) {
	x := startFormal0037(t)
	row := x.register0037(t)
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store, d: row}
	x.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	x.cancelDraft43(t, row)
	db, ctx := x.db.Client, x.ctx
	old := db.HcmPerDocket.GetX(ctx, row.ID)
	before := db.HcmPerEntryAccess.Query().Where(a.CaseID(row.CaseID)).OnlyX(ctx)
	got := x.doubleClick43(t, old)
	next := db.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.CaseIDNEQ(row.CaseID)).OnlyX(ctx)
	require.Equal(t, object{"newCaseId": fmt.Sprint(next.CaseID)}, got)
	require.Equal(t, "FILL", next.Stage)
	// 旧单取消时钟不重新计算，新单不提前开放登录。
	after := db.HcmPerEntryAccess.Query().Where(a.CaseID(next.CaseID)).OnlyX(ctx)
	require.Equal(t, before.UserID, after.UserID)
	require.Equal(t, "PENDING", after.State)
	require.Nil(t, after.BindingID)
	require.Equal(t, before.ExpiresAt, db.HcmPerEntryAccess.GetX(ctx, before.ID).ExpiresAt)
}

// TestPER0043FilledReissue 本人已填写后取消，独立经办按原内容重开必须重核全部材料。
func TestPER0043FilledReissue(t *testing.T) {
	x := startFormal0037(t)
	other := x.approvalAgent(t, "entry", "verify")
	v := x.fill0037(t, x.register0037(t))
	x.cancelDraft43(t, v.d)
	old := x.db.Client.HcmPerDocket.GetX(x.ctx, v.d.ID)
	x.checkCancelledUse43(t, old)
	x.reissue43(t, other, old)
}

// checkCancelledUse43 原单正式取消后仍在保留期，缺少在办解除凭据则不准读。
func (x *formal0037) checkCancelledUse43(t *testing.T, old *ent.HcmPerDocket) {
	t.Helper()
	var form data.FormContent
	ensure(t, json.Unmarshal(old.Form, &form))
	tx, err := x.db.Client.Tx(x.ctx)
	ensure(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	u := tx.HcmPerRetention.Query().Where(ret.SecretID(form.Offer)).OnlyX(x.ctx)
	k := data.PurgeUse{Tenant: u.TenantID, ID: u.ID, Version: u.Version}
	check := func(want data.PurgeDecision) {
		out, err := (data.RetentionRepo{}).Classify(x.ctx, tx, []data.PurgeUse{k})
		ensure(t, err)
		require.Equal(t, want, out[k])
	}
	// 仅在回滚事务内移走凭据，不改变后续重开使用的真实原单。
	check(data.PurgeKeep)
	tx.HcmPerExclusion.Update().Where(e.CaseID(old.CaseID)).ClearClosedAt().ExecX(x.ctx)
	check(data.PurgePending)
}

// doubleClick43 使用独立连接与不同请求号，验证原单结束版唯一关联。
func (x *formal0037) doubleClick43(t *testing.T, row *ent.HcmPerDocket) object {
	t.Helper()
	srv := httptest.NewServer(x.http)
	defer srv.Close()
	start := make(chan struct{})
	results := make(chan object, 2)
	run := func() {
		<-start
		code, out := personnelPost(srv, x.reader.token, reissuePath43, reissueRequest43(row))
		if code != 200 {
			out = object{"status": code}
		}
		results <- out
	}
	// 同一结束版只应命中一次实际创建。
	go run()
	go run()
	close(start)
	first, second := <-results, <-results
	require.Equal(t, first, second)
	require.Contains(t, first, "newCaseId")
	return first
}

// cancelDraft43 模拟尚未接入的送审前取消事务，只关闭真实原单与占用，不直接建立原单、审批或工作。
func (x *formal0037) cancelDraft43(t *testing.T, row *ent.HcmPerDocket) {
	t.Helper()
	ctx, db, u := x.ctx, x.db.Client, x.maker.User
	b := db.HcmPersonBinding.GetX(ctx, row.OwnerBindingID)
	actor := roles.Actor{TenantID: u.TenantID, UserID: u.UserID, MembershipID: u.MembershipID, Epoch: u.Epoch, BookID: u.BookID, Choice: u.Choice}
	o := data.EntryOperator{Actor: actor, Binding: b.ID, Person: b.PersonKey, At: time.Now().UTC()}
	entry := db.HcmPerEntryAccess.Query().Where(a.CaseID(row.CaseID), a.StateNEQ("INVALID")).OnlyX(ctx)
	// 以当前版本调用回收，同一事务内完成取消和释放。
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		cmd, err := tx.HcmCommand.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetActorKey(b.PersonKey).SetActionCode("PER_ENTRY_CANCEL").
			SetObjectKey(fmt.Sprint(row.CaseID)).SetRequestKey(rand.Text()).SetRequestDigest(strings.Repeat("a", 64)).SetTraceID(rand.Text()).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(row.ID)).Save(ctx)
		if err != nil {
			return err
		}
		k := data.EntryExpiry{Tenant: u.TenantID, User: uint32(entry.UserID), Epoch: entry.Epoch, Access: entry.ID, Version: entry.Version, Command: cmd.ID, At: o.At}
		if err = o.Cancel(ctx, tx, row.RevisionID, k); err != nil {
			return err
		}
		return x.closeDraft43(tx, row, o.At)
	}).Err)
}

// closeDraft43 仅测试送审前当前经办的取消，旧登录代次与旧证据照常保留。
func (x *formal0037) closeDraft43(tx *ent.Tx, row *ent.HcmPerDocket, at time.Time) error {
	err := tx.HcmPerDocket.UpdateOne(row).Where(d.Version(row.Version), d.StageIn("FILL", "VERIFY"), d.OwnerMember(int64(x.maker.User.MembershipID))).
		SetStage("CANCELLED").SetUpdatedAt(at).AddVersion(1).Exec(x.ctx)
	if err != nil {
		return err
	}
	return tx.HcmPerExclusion.Update().Where(e.CaseID(row.CaseID), e.ClosedAtIsNil()).SetClosedAt(at).SetUpdatedAt(at).AddVersion(1).Exec(x.ctx)
}

// TestPER0043ExpiredReissue 电话的使用期限已到，仍有密文也不能带出。新单已经受理后不再借重试复制。
func TestPER0043ExpiredReissue(t *testing.T) {
	x := startFormal0037(t)
	v := x.fill0037(t, x.register0037(t))
	x.cancelDraft43(t, v.d)
	db, ctx := x.db.Client, x.ctx
	old := db.HcmPerDocket.GetX(ctx, v.d.ID)
	var src, dst data.FormContent
	ensure(t, json.Unmarshal(old.Form, &src))
	x.endUse43(t, src.Fields["phone"].Ref)
	q := reissueRequest43(old)
	got := x.reader.call(t, reissuePath43, q, 200)
	next := db.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.CaseIDNEQ(old.CaseID)).OnlyX(ctx)
	// 未过期的值仍应各有副本，缺项须回到本人填写。
	ensure(t, json.Unmarshal(next.Form, &dst))
	require.Equal(t, "FILL", next.Stage)
	require.NotContains(t, dst.Fields, "phone")
	require.Positive(t, dst.Fields["name"].Ref)
	require.NotEqual(t, src.Fields["name"].Ref, dst.Fields["name"].Ref)
	x.endUse43(t, src.Offer)
	require.Equal(t, got, x.reader.call(t, reissuePath43, q, 200))
	require.Equal(t, 2, db.HcmPerDocket.Query().Where(d.Kind("ENTRY")).CountX(ctx))
}

// endUse43 让原单的对应一项用途截止，不清除原件或伪造新单。
func (x *formal0037) endUse43(t *testing.T, secret int64) {
	t.Helper()
	require.Positive(t, secret)
	u := x.db.Client.HcmPerRetention.Query().Where(ret.SecretID(secret)).OnlyX(x.ctx)
	require.True(t, time.Now().After(u.FromAt))
	u.Update().SetUseUntil(time.Now().UTC()).AddVersion(1).ExecX(x.ctx)
}
