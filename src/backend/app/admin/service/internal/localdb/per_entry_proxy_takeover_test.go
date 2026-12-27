// 代录接手后按当前绑定和填写代次继续，原代录事实、接手依据与本次实际操作分别可查。
package localdb

import (
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"testing"
)

// TestPER0025ProxyTakeover 经办换人后旧稿和原经办都不能写，新经办可在原待核验单改错。
func TestPER0025ProxyTakeover(t *testing.T) {
	f := issuedGuard(t)
	s := f.store25(t, f.actor())
	before := f.proxySubmitted25(t, s)
	f.takeover25(t, s)
	after := f.review()
	require.Greater(t, after.Target.Epoch, before.Target.Epoch)
	require.NotEqual(t, after.Binding, before.Binding)
	// 原经办即使拿到新版，也不能借原代录说明取得新权限。
	before.Action = "PROXY_SUBMIT"
	save := func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, before) }
	require.Error(t, f.write(save))
	before.Target, before.OwnerEpoch = after.Target, after.OwnerEpoch
	require.Error(t, f.write(save))
	after.Actor, after.Action, after.Command = "other", "PROXY_SAVE", f.command("proxy", "other")
	after.Values = map[string]int64{"phone": f.proxyValue25(t, s, after, data.SecretWrite{Item: "PHONE", Plain: []byte("13800000000")})}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, after) }))
	f.proxyHistory25(t, before, after)
	verifyEntryGuard(t, f.db)
}

// proxySubmitted25 经办有独立代录原因，原稿已提交待核验。
func (f entryGuard) proxySubmitted25(t *testing.T, s data.SecretRepo) data.EntryReviewCommand {
	t.Helper()
	q := f.review()
	q.Action = "TO_PROXY"
	q.Reason = f.seal25(t, s, q, "REASON")
	save := func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }
	require.NoError(t, f.write(save))
	q = f.review()
	q.Action = "PROXY_SUBMIT"
	require.NoError(t, f.write(save))
	return f.review()
}

// proxyValue25 实际填写人和当前变更命令产生同一原单下的受控引用。
func (f entryGuard) proxyValue25(t *testing.T, s data.SecretRepo, q data.EntryReviewCommand, w data.SecretWrite) int64 {
	t.Helper()
	key := map[string]string{"PHONE": "phone", "NAME": "name", "ID": "identity.number", "PROFILE": "identity.kind", "CARD": "bank.name"}[w.Item]
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	w.Use = data.SecretUse{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID, Command: q.Command, Company: d.CompanyKey, Subject: d.SubjectKey, Scope: fmt.Sprintf("entry/%d/%s", d.RevisionID, key)}
	defer clear(w.Plain)
	var ref data.SecretRef
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		ref, err = s.Write(f.ctx, tx, w)
		return err
	}))
	return ref.ID
}

// takeover25 原单锁内使用公共接手判定和真实参与记录转交另一绑定。
func (f entryGuard) takeover25(t *testing.T, s data.SecretRepo) {
	t.Helper()
	m, b := f.checker()
	q := f.review()
	officer := f.officer25()
	q.Command = f.command("assign", "officer")
	// 分派、原经办和新经办均取各自的账号及绑定。
	k := perstore.Takeover{Officer: officer, Owner: flow.Actor{MemberID: uint32(q.Member), BindingID: q.Binding, PersonKey: q.Actor},
		Next: flow.Actor{MemberID: uint32(m), BindingID: b, PersonKey: "other"}, Cause: "SCOPE_LOST", ReasonID: f.seal25(t, s, q, "REASON"), Basis: q.Digest, At: q.At}
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		k.Docket = tx.HcmPerDocket.Query().ForUpdate().OnlyX(f.ctx)
		k.Revision = tx.HcmRevision.GetX(f.ctx, q.Target.Revision)
		var err error
		k.Parties, err = perstore.LoadParties(f.ctx, tx, k.Docket)
		if err != nil {
			return err
		}
		// 接手不改动旧资料，真正的改错由新经办在下一命令办理。
		if err = k.Prepare(); err != nil {
			return err
		}
		return k.Save(f.ctx, tx, tx.HcmCommand.GetX(f.ctx, q.Command))
	}))
}

// officer25 独立处置人不与原经办或接手人共享账号或绑定。
func (f entryGuard) officer25() flow.Actor {
	c, ctx := f.db.Client, f.ctx
	u := c.User.Create().SetTenantID(f.hr.TenantID).SetUsername("officer").SaveX(ctx)
	c.HcmAccountEpoch.Create().SetID(int64(u.ID)).ExecX(ctx)
	m := c.Membership.Create().SetTenantID(f.hr.TenantID).SetUserID(u.ID).SetIsPrimary(true).SaveX(ctx)
	b := c.HcmPersonBinding.Create().SetUserID(int64(u.ID)).SetPersonKey("officer").SetBoundAt(f.draft.Registration.At).SetEvidenceRef("officer").SaveX(ctx)
	return flow.Actor{MemberID: m.ID, BindingID: b.ID, PersonKey: b.PersonKey}
}

// proxyHistory25 原代录原因与实际改错人的身份必须分别保留。
func (f entryGuard) proxyHistory25(t *testing.T, before, after data.EntryReviewCommand) {
	t.Helper()
	c := f.db.Client
	d := c.HcmPerDocket.Query().OnlyX(f.ctx)
	var form data.FormContent
	require.NoError(t, json.Unmarshal(d.Form, &form))
	require.Equal(t, before.Binding, form.ProxyBy)
	require.Positive(t, form.Reason)
	require.Equal(t, after.Values["phone"], form.Fields["phone"].Ref)
	record := c.HcmPerEvidence.Query().Where(e.CommandID(after.Command)).OnlyX(f.ctx)
	require.Equal(t, after.Binding, record.BindingID)
	require.Equal(t, after.Actor, record.ActorKey)
	require.Equal(t, after.Member, record.MemberID)
	require.Equal(t, after.Target.Revision, record.RevisionID)
}
