// 本人只有本单本版可写。双请求争用同一填写代，迟到提交不得覆盖。
package data

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

// formFixture 模拟已完成平台激活后的合法入口，实际办理稿由发单生成。
func formFixture(t *testing.T) (context.Context, *ent.Client, SelfWrite) {
	ctx, c := entryDB(t)
	v := issueDraft(ctx, c)
	_, err := issueTx(ctx, c, v, issueReceipt)
	require.NoError(t, err)
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	e := c.HcmPerEntryAccess.Query().OnlyX(ctx)
	e = e.Update().SetBindingID(81).SetState("WRITABLE").AddVersion(1).SaveX(ctx)
	c.HcmPersonBinding.Create().SetID(81).SetUserID(e.UserID).SetPersonKey("employee").SetBoundAt(v.Registration.At).SetEvidenceRef("activated").ExecX(ctx)
	// 所有提交夹具均须有本人的同版声明，不能只给一个正数。
	for _, id := range []int64{55, 61, 80} {
		seededReviewProof(ctx, c, d.RevisionID, ReviewClaim{Proof: id, Book: e.BookID, Member: e.MemberID, Binding: 81, Actor: "employee"})
	}
	// 模拟 EntrySession 经核的受限会话。
	s := identity.EntryScope{Tenant: v.Registration.Tenant, Book: e.BookID, Case: e.CaseID, Access: e.ID, Version: e.Version,
		Binding: *e.BindingID, Epoch: e.Epoch, Member: uint32(e.MemberID), User: uint32(e.UserID)}
	keys, err := NewSecretKeys(keys19("NAME", "ID"))
	require.NoError(t, err)
	return ctx, c, SelfWrite{Session: s, Store: SecretRepo{DB: c, Keys: keys}, Command: v.Registration.Command, Target: formTarget(d), At: time.Now().UTC(), Digest: strings.Repeat("d", 64), Values: map[string]int64{"name": 501}}
}

// formTx 由外层事务控制密封、提交和审核证据的原子性。
func formTx(ctx context.Context, c *ent.Client, in SelfWrite) error {
	tx, err := c.Tx(ctx)
	if err != nil {
		return err
	}
	if err = SaveEntryForm(ctx, tx, in); err != nil {
		if rollback := tx.Rollback(); rollback != nil {
			return rollback
		}
		return err
	}
	return tx.Commit()
}

// TestPER0035Version 两个页面基于同一版填写，先提交者获胜。
func TestPER0035Version(t *testing.T) {
	ctx, c, v := formFixture(t)
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- formTx(ctx, c, v) }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	require.NoError(t, a)
	require.Error(t, b)
	saveThenSubmit(t, ctx, c, v)
}

// saveThenSubmit 保存版仍可提交，不必重复修改未退回字段。
func saveThenSubmit(t *testing.T, ctx context.Context, c *ent.Client, v SelfWrite) {
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	require.Equal(t, v.Target.Version+1, d.Version)
	// 保存不切换步骤，提交才需要新证据。
	require.Equal(t, v.Target.Epoch, d.FillEpoch)
	require.JSONEq(t, `{"offer":"41","fields":{"name":{"ref":"501","edition":"1","source":"SELF"}}}`, string(d.Form))
	v.Target = formTarget(d)
	v.Submit, v.Values, v.Truth = true, nil, 55
	require.NoError(t, formTx(ctx, c, v))
	submittedForm(t, ctx, c, v)
}

// submittedForm 不带真实证据或错步骤不得二次投递。
func submittedForm(t *testing.T, ctx context.Context, c *ent.Client, v SelfWrite) {
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	require.Equal(t, "VERIFY", d.Stage)
	require.Equal(t, v.Target.Epoch+1, d.FillEpoch)
	require.JSONEq(t, "[]", string(d.AllowedFields))
	require.JSONEq(t, `{"offer":"41","fields":{"name":{"ref":"501","edition":"1","source":"SELF"}},"truth":"55"}`, string(d.Form))
	v.Target = formTarget(d)
	require.Error(t, formTx(ctx, c, v))
}

// TestPER0035Guard 错人、错代、过期、伪字段和缺勾选均不得改变办理稿。
func TestPER0035Guard(t *testing.T) {
	ctx, c, v := formFixture(t)
	for _, edit := range []func(*SelfWrite){
		func(q *SelfWrite) { q.Target.Revision++ }, func(q *SelfWrite) { q.Target.Epoch++ }, func(q *SelfWrite) { q.Session.Binding++ },
		func(q *SelfWrite) { q.Session.Version++ }, func(q *SelfWrite) { q.Session.User++ }, func(q *SelfWrite) { q.Session.Epoch++ },
		func(q *SelfWrite) { q.Submit = true }, func(q *SelfWrite) { q.Values = map[string]int64{"amount": 12} },
		func(q *SelfWrite) { q.Values = map[string]int64{"bank.name": 12} }, func(q *SelfWrite) { q.Values = nil },
	} {
		bad := v
		edit(&bad)
		require.Error(t, formTx(ctx, c, bad))
	}
	// 在本人会话验证之后失效的入口仍须阻止。
	c.HcmPerEntryAccess.Update().SetExpiresAt(v.At).ExecX(ctx)
	require.Error(t, formTx(ctx, c, v))
	require.Equal(t, v.Target.Version, c.HcmPerDocket.Query().OnlyX(ctx).Version)
}

// TestPER0035Returns 只读项须核对准确版本，退回项必须修改，未点名项不许夹带。
func TestPER0035Returns(t *testing.T) {
	ctx, c, v := formFixture(t)
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	raw := `{"offer":"41","fields":{"phone":{"ref":"301","edition":"2","source":"SHARED"}},
	"returns":{"name":{"reason":"421","edition":"0"},"phone":{"reason":"422","edition":"2","readOnly":true}}}`
	d = d.Update().SetStage("SUPPLEMENT").SetForm([]byte(raw)).AddVersion(1).AddFillEpoch(1).SaveX(ctx)
	v.Target, v.Submit, v.Truth = formTarget(d), true, 80
	v.Confirm = map[string]int64{"phone": 1}
	require.Error(t, formTx(ctx, c, v))
	v.Confirm["phone"] = 2
	// 未修改、夹带已通过项、修改只读项均拒绝。
	for _, refs := range []map[string]int64{nil, {"name": 551, "identity.kind": 901}, {"name": 552, "phone": 902}} {
		v.Values = refs
		require.Error(t, formTx(ctx, c, v))
	}
	v.Values = map[string]int64{"name": 553}
	require.NoError(t, formTx(ctx, c, v))
	require.Equal(t, "VERIFY", c.HcmPerDocket.Query().OnlyX(ctx).Stage)
}
