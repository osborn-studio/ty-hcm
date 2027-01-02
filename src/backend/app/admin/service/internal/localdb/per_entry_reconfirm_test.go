// 只读共用现值变化后，员工无需改卡，只能对当前受控版本重新确认。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
	"time"
)

// TestPER0025ReadOnlyRecheck 核验中和审批退回时都要进入待补交，保留无关已核项。
func TestPER0025ReadOnlyRecheck(t *testing.T) {
	for _, stage := range []string{"VERIFY", "RETURNED"} {
		t.Run(stage, func(t *testing.T) {
			f, w := submitted25(t)
			f.passPair25(t)
			if stage == "RETURNED" {
				d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
				d.Update().SetStage(stage).AddVersion(1).SetUpdatedAt(time.Now().UTC()).ExecX(f.ctx)
			}
			// 恢复任职并采用在用卡后，仅重新打开一次。
			v := f.currentCard25(t)
			form := f.reload25(t, w)
			require.Equal(t, "SUPPLEMENT", form.Stage)
			require.True(t, form.Writable && !form.CanEdit("bank.number"))
			w.Session.Version = f.sharedAccessVersion25(t, w)
			f.confirm25(t, w, form, v)
			verifyEntryGuard(t, f.db)
		})
	}
}

// submitted25 员工通过真实账号和绑定交本人声明，随后另一公司恢复在职。
func submitted25(t *testing.T) (entryGuard, data.SelfWrite) {
	t.Helper()
	f := guardedEntry(t)
	f.draft.Registration.Subject = "subject"
	_, err := f.issue()
	require.NoError(t, err)
	w := f.activeForm(t)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.SaveEntryForm(f.ctx, tx, w) }))
	return f, w
}

// passPair25 以不同凭据核实电话和银行卡，只有用卡依据将发生变化。
func (f entryGuard) passPair25(t *testing.T) {
	t.Helper()
	q := f.review()
	k := data.ReviewClaim{Member: q.Member, Binding: q.Binding, Actor: q.Actor}
	q.Items = []data.EntryItemDecision{
		{Key: "phone", Generation: 1, Proof: f.proof(q.Target.Revision, k), Pass: true},
		{Key: "bank.number", Generation: 1, Proof: f.proof(q.Target.Revision, k), Pass: true},
	}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }))
}

// currentCard25 在另一公司生效工作下真实密封并采用当前整卡。
func (f entryGuard) currentCard25(t *testing.T) *ent.HcmPerProfile {
	t.Helper()
	rev := f.revision(t, "branch", "entry")
	p := f.person(rev)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return f.employ(tx, p, rev, "branch") }))
	uses := f.works25(t)
	a := f.draft.Registration
	s := f.store25(t, f.actor())
	cmd := f.command("apply", "operator")
	// 使用同一个实际任职段的公司和账套登记独立用途。
	u := data.SecretUse{Tenant: p.TenantID, Book: a.Book, Command: cmd, Person: p.ID, Company: "branch", Subject: p.PersonKey, Scope: "profile/change"}
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		ref, err := s.Write(f.ctx, tx, data.SecretWrite{Use: u, Item: "CARD", Plain: []byte(`{"name":"合成银行","number":"001234567890"}`)})
		if err != nil {
			return err
		}
		_, err = data.AdoptProfile(f.ctx, tx, data.ProfileAdoption{Tenant: p.TenantID, Person: p.ID, At: a.At, Command: cmd, Field: "CARD", Uses: uses, Revision: &rev, Secret: ref.ID})
		return err
	}))
	return f.db.Client.HcmPerProfile.Query().OnlyX(f.ctx)
}

// reload25 通过同一员工账号和当前原单读取填写对象。
func (f entryGuard) reload25(t *testing.T, w data.SelfWrite) data.EntryForm {
	t.Helper()
	var form data.EntryForm
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		form, err = data.LoadEntryForm(f.ctx, tx, w.Session, time.Now().UTC())
		return err
	}))
	return form
}

// confirm25 必须逐项对准在用版并留新的真实性证据，旧版和遗漏均不得通过。
func (f entryGuard) confirm25(t *testing.T, w data.SelfWrite, form data.EntryForm, v *ent.HcmPerProfile) {
	t.Helper()
	c := f.db.Client
	require.Equal(t, "PASSED", c.HcmPerReview.Query().Where(review.ObjectKey("phone")).OnlyX(f.ctx).State)
	require.Equal(t, "INVALID", c.HcmPerReview.Query().Where(review.ObjectKey("bank.number")).OnlyX(f.ctx).State)
	require.Equal(t, *v.SecretID, form.Content.Fields["bank.number"].Ref)
	require.True(t, form.Content.Returns["bank.number"].ReadOnly)
	require.Zero(t, form.Content.Truth)
	// 重读不能再次升版，版本不匹配时保留待补交。
	w.Target = form.Target
	w.Truth = f.proof(w.Target.Revision, data.ReviewClaim{Member: int64(w.Session.Member), Binding: w.Session.Binding, Actor: "subject"})
	require.Equal(t, w.Target, f.reload25(t, w).Target)
	submit := func(tx *ent.Tx) error { return data.SaveEntryForm(f.ctx, tx, w) }
	require.Error(t, f.write(submit))
	w.Confirm = map[string]int64{"bank.name": v.Edition, "bank.number": v.Edition + 1}
	require.Error(t, f.write(submit))
	w.Confirm["bank.number"] = v.Edition
	require.NoError(t, f.write(submit))
	require.Equal(t, "VERIFY", f.reload25(t, w).Stage)
}

// TestPER0025RecheckStage 仅现卡变化和任职恢复都不能停在没有本人办理入口的步骤。
func TestPER0025RecheckStage(t *testing.T) {
	for _, stage := range []string{"VERIFY", "RETURNED", "SUPPLEMENT"} {
		for _, was := range []bool{true, false} {
			k := perstore.EntryProfile{Stage: stage, Shared: true, WasShared: was, Changed: perstore.CardValue}
			p := k.Reconcile()
			require.Equal(t, "SUPPLEMENT", p.Stage)
			require.True(t, p.ReadOnly && p.Reconfirm && !p.MaySubmit)
			require.Zero(t, p.Collect)
		}
	}
}

// sharedAccessVersion25 另一公司在职后只更新本单入口版本，不能给旧入口或其他账号重认资格。
func (f entryGuard) sharedAccessVersion25(t *testing.T, w data.SelfWrite) int64 {
	t.Helper()
	err := f.write(func(tx *ent.Tx) error {
		_, err := data.LoadEntryForm(f.ctx, tx, w.Session, time.Now().UTC())
		return err
	})
	// 入口已换版，读写都按已变化处理，不能当作找不到或服务故障。
	require.ErrorIs(t, err, roles.ErrWorkSetChanged, "旧入口未失效或读取异常")
	require.ErrorIs(t, err, roles.ErrConflict, "旧入口未失效或读取异常")
	// 从原入口核对本单身份，只允许专用标记和版本变化。
	s := w.Session
	a := f.db.Client.HcmPerEntryAccess.GetX(f.ctx, s.Access)
	require.False(t, a.Dedicated)
	require.Equal(t, s.Version+1, a.Version)
	require.Equal(t, s.Epoch, a.Epoch)
	require.Equal(t, int64(s.User), a.UserID)
	require.Equal(t, int64(s.Member), a.MemberID)
	require.Equal(t, &s.Binding, a.BindingID)
	return a.Version
}
