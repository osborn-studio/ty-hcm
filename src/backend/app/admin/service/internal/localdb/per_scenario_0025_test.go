// P74、P103 第二公司收到原填写资格后，另一工作已成为实际在职，改卡须走独立核对。
package localdb

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	segment "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
	"time"
)

// TestPER0025CurrentWork 本人与代录均不得在入职单改写跨公司共用现值。
func TestPER0025CurrentWork(t *testing.T) {
	for _, mode := range []string{"SELF", "PROXY"} {
		t.Run(mode, func(t *testing.T) {
			f, m := filling25(t)
			if mode == "PROXY" {
				f.proxyChange25(t, m)
			} else {
				f.selfChange25(t, m)
			}
			verifyEntryGuard(t, f.db)
		})
	}
}

// filling25 发出可写新单并取得本人入口，随后原公司重新有生效工作，旧许可不再可信。
func filling25(t *testing.T) (entryGuard, data.EntryMaterials) {
	t.Helper()
	f := guardedEntry(t)
	f.draft.Writable = append(f.draft.Writable, "bank.name", "bank.number", "bank.photo")
	f.draft.Registration.Subject = "subject"
	_, err := f.issue()
	require.NoError(t, err)
	m := f.materials25(t)
	m.Command = f.command("entry-material", "subject")
	// 模拟另一公司先完成正式工作落账，受测入职单未收到新的可写清单。
	rev := f.revision(t, "branch", "entry")
	p := f.person(rev)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return f.employ(tx, p, rev, "branch") }))
	return f, m
}

// selfChange25 经 0019 正式密封入口直交整卡、手机号、姓名和证件，全部保留原稿。
func (f entryGuard) selfChange25(t *testing.T, m data.EntryMaterials) {
	t.Helper()
	before := f.db.Client.HcmPerSecret.Query().CountX(f.ctx)
	for _, values := range []map[string]string{
		{"bank.name": "合成银行", "bank.number": "0012345678901234"},
		{"phone": "+8613800009999"}, {"name": "合成新姓名"},
		{"identity.kind": "PASSPORT", "identity.number": "A01234567"},
	} {
		// 直接提交合法的标量和整组字段，服务端必须复核有效工作。
		err := f.write(func(tx *ent.Tx) error { return m.Save(f.ctx, tx, values) })
		require.ErrorIs(t, err, roles.ErrForbidden)
	}
	require.Equal(t, before, f.db.Client.HcmPerSecret.Query().CountX(f.ctx))
	require.Equal(t, m.Write.Target.Version, f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx).Version)
}

// proxyChange25 改为代录后仍不能借旧的权限清单直接换卡。
func (f entryGuard) proxyChange25(t *testing.T, m data.EntryMaterials) {
	t.Helper()
	q := f.review()
	q.Action = "TO_PROXY"
	q.Reason = f.seal25(t, m.Store, q, "REASON")
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }))
	f.forbidCard25(t, m)
}

// forbidCard25 在代录的填写及核验阶段各自验证同一份只读限制。
func (f entryGuard) forbidCard25(t *testing.T, m data.EntryMaterials) {
	t.Helper()
	q := f.review()
	q.Action = "PROXY_SAVE"
	card := f.seal25(t, m.Store, q, "CARD")
	q.Values = map[string]int64{"bank.number": card, "bank.name": card}
	// 拒绝后代录原稿不能出现这份卡号或新的填写代。
	err := f.write(func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) })
	require.ErrorIs(t, err, roles.ErrForbidden)
	require.Equal(t, q.Target, f.review().Target)
}

// seal25 通过本次原单的实际命令密封代录说明和合成工资卡。
func (f entryGuard) seal25(t *testing.T, s data.SecretRepo, q data.EntryReviewCommand, item string) int64 {
	t.Helper()
	a := f.draft.Registration
	u := data.SecretUse{Tenant: q.Tenant, Book: q.Book, Case: q.Target.Case, Company: a.Company, Subject: a.Subject, Scope: "entry/" + item, Command: q.Command}
	raw := []byte("合成代录事由")
	if item == "CARD" {
		raw = []byte(`{"name":"合成银行","number":"0012345678901234"}`)
	}
	// 代录写入前先完成真实密封，不用任意数字冒充资料。
	var ref data.SecretRef
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		ref, err = s.Write(f.ctx, tx, data.SecretWrite{Use: u, Item: item, Plain: raw})
		return err
	}))
	clear(raw)
	return ref.ID
}

// TestPER0025ProxyUnconfirmed 代录重核仍未取得本人的真实性确认，核验阶段也不能再改现卡。
func TestPER0025ProxyUnconfirmed(t *testing.T) {
	f, m := filling25(t)
	q := f.review()
	q.Action = "TO_PROXY"
	q.Reason = f.seal25(t, m.Store, q, "REASON")
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }))
	q = f.review()
	q.Action = "PROXY_SUBMIT"
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }))
	// 以落库版本核验代录依据和本人状态。
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	var form data.FormContent
	require.NoError(t, json.Unmarshal(d.Form, &form))
	require.Equal(t, "VERIFY", d.Stage)
	require.Positive(t, form.Reason)
	require.Equal(t, q.Binding, form.ProxyBy)
	require.Zero(t, form.Truth)
	f.forbidCard25(t, m)
}

// finishWork25 结束指定公司的最后一段主职和对应的工作，其他公司继续在职。
func (f entryGuard) finishWork25(t *testing.T, work int64) {
	t.Helper()
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		s := tx.HcmPerSegment.Query().Where(segment.EmploymentID(work)).OnlyX(f.ctx)
		until := s.ValidFrom.AddDate(0, 1, 0)
		now := time.Now().UTC()
		tx.HcmPerSegment.UpdateOne(s).SetValidUntil(until).AddVersion(1).SetUpdatedAt(now).ExecX(f.ctx)
		return tx.HcmPerEmployment.UpdateOneID(work).SetExitRef("exit").SetValidUntil(until).AddVersion(1).SetUpdatedAt(now).Exec(f.ctx)
	}))
}

// works25 在同一办理事务中查询本人的有效工作。
func (f entryGuard) works25(t *testing.T) []data.ProfileUse {
	t.Helper()
	a := f.draft.Registration
	p := f.db.Client.HcmPerPerson.Query().OnlyX(f.ctx)
	var uses []data.ProfileUse
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		uses, err = data.LockProfileWorks(f.ctx, tx, data.ProfileWorkQuery{Tenant: p.TenantID, Person: p.ID, At: a.At})
		return err
	}))
	return uses
}

// TestPER0025ReopenBoth 重开规则按当前生效工作分流，已恢复须重认现值，最后工作截止须重拍两证。
func TestPER0025ReopenBoth(t *testing.T) {
	f, _ := filling25(t)
	before := f.works25(t)
	require.Len(t, before, 1)
	plan := perstore.EntryProfile{Stage: "REOPEN", Shared: len(before) > 0}.Reconcile()
	require.Equal(t, "VERIFY", plan.Stage)
	require.True(t, plan.ReadOnly && plan.Reconfirm)
	require.False(t, plan.AllowChange(perstore.CardValue) || plan.MaySubmit)
	// 曾在职但重开前已截止，旧核验和旧确认均不得沿用。
	f.finishWork25(t, before[0].Work)
	after := f.works25(t)
	require.Empty(t, after)
	plan = perstore.EntryProfile{Stage: "REOPEN", WasShared: len(before) > 0, Shared: len(after) > 0}.Reconcile()
	require.Equal(t, "FILL", plan.Stage)
	require.True(t, plan.RevokeSession && plan.Reconfirm && !plan.MaySubmit)
	require.Equal(t, perstore.CardPhoto|perstore.IDPhoto, plan.Collect)
	verifyEntryGuard(t, f.db)
}
