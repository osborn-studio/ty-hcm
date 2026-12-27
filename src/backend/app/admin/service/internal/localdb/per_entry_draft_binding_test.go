// 手工草稿的修订主体是门店，登记、填写人与入职办理单仍属于同一员工。
package localdb

import (
	"crypto/rand"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
)

// TestPER0025ManualDraft 从已有门店草稿发起，激活后本人能加载同一原单、密封保存并回读。
func TestPER0025ManualDraft(t *testing.T) {
	f := guardedEntry(t)
	f.storeDraft25(t)
	id, err := f.issue()
	require.NoError(t, err)
	require.Equal(t, f.draft.Registration.Case, id)
	m := f.materials25(t)
	// 验证实际员工拿到的仍为原门店核准的修订。
	load := func(tx *ent.Tx) error {
		form, err := data.LoadEntryForm(f.ctx, tx, m.Write.Session, m.Write.At)
		if err != nil {
			return err
		}
		require.True(t, form.Writable && form.CanEdit("name"))
		require.Equal(t, f.draft.Revision, form.Target.Revision)
		return nil
	}
	// 原入口必须能继续在同一版写入，不能重建第二张单。
	require.NoError(t, f.write(load))
	require.NoError(t, f.write(func(tx *ent.Tx) error { return m.Save(f.ctx, tx, map[string]string{"name": "合成姓名"}) }))
	require.NoError(t, f.write(load))
	require.Equal(t, m.Write.Target.Version+1, f.review().Target.Version)
	verifyEntryGuard(t, f.db)
}

// storeDraft25 在发起前保留手工来源门店键及核准的门店载荷。
func (f *entryGuard) storeDraft25(t *testing.T) {
	t.Helper()
	a := &f.draft.Registration
	k := fmt.Sprint(f.draft.Store)
	require.NotEqual(t, k, a.Subject)
	require.NoError(t, f.write(func(c *ent.Tx) error {
		root := c.HcmCase.Create().SetTenantID(int64(a.Tenant)).SetBookID(a.Book).SetCompanyKey(a.Company).SetObjectKey(rand.Text()).SetBusinessCode("PER").SaveX(f.ctx)
		r := c.HcmRevision.Create().SetTenantID(root.TenantID).SetBookID(a.Book).SetCaseID(root.ID).SetSubjectKey(k).
			SetRevisionNo(root.CurrentNo).SetOwnerMemberID(int64(a.Issuer)).SetOwnerBindingID(f.draft.Binding).SetFormKey("entry").
			SetFormVersion("1").SetApprovalState("DRAFT").SetPayload([]byte(fmt.Sprintf(`{"Store":%q}`, k))).SaveX(f.ctx)
		a.Case, f.draft.Revision, f.draft.Expected = root.ID, r.ID, r.Version
		return nil
	}))
}

// TestPER0025IssuedStore 新发单的审批主体与手工草稿一致，员工仍取原登记和办理单。
func TestPER0025IssuedStore(t *testing.T) {
	f := issuedGuard(t)
	db, ctx := f.db.Client, f.ctx
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	r := db.HcmRevision.GetX(ctx, d.RevisionID)
	reg := db.HcmPerRegistration.Query().OnlyX(ctx)
	require.NotNil(t, r.SubjectKey)
	require.Equal(t, fmt.Sprint(d.OrgID), *r.SubjectKey)
	require.JSONEq(t, "{}", string(r.Payload))
	require.Equal(t, reg.SubjectKey, d.SubjectKey)
	require.Equal(t, f.draft.Registration.Subject, d.SubjectKey)
	// 本人填写从原单与已核登记取员工，不能把门店号直接当作员工。
	m := f.materials25(t)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return m.Save(ctx, tx, map[string]string{"name": "测试新员工"}) }))
	verifyEntryGuard(t, f.db)
}
