// 用同一原单验证代录切换、审核留因和关联失效，旧页面及旧结论不得重用。
package data

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// reviewCommand 经办成员和绑定来自原单，所有资料引用均为合成值。
func reviewCommand(ctx context.Context, c *ent.Client) EntryReviewCommand {
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	return EntryReviewCommand{Target: formTarget(d), Member: d.OwnerMember, Binding: d.OwnerBindingID, OwnerEpoch: d.OwnerEpoch, Tenant: d.TenantID,
		Book: d.BookID, Actor: "issuer", Command: 19, At: time.Now().UTC().Truncate(time.Second), Digest: strings.Repeat("e", 64),
		Permitted: []string{"phone", "name", "identity.photo", "identity.number", "identity.kind"}}
}

// reviewTx 命令失败连同字段、旧核验和代录资格一起回滚。
func reviewTx(ctx context.Context, c *ent.Client, v EntryReviewCommand) error {
	tx, err := c.Tx(ctx)
	if err != nil {
		return err
	}
	if err = RecordEntryReview(ctx, tx, v); err != nil {
		if rollback := tx.Rollback(); rollback != nil {
			return rollback
		}
		return err
	}
	return tx.Commit()
}

// TestPER0036Switch 转代录必须留因和真实经办，双向切换保留原值并升代。
func TestPER0036Switch(t *testing.T) {
	ctx, c, w := formFixture(t)
	require.NoError(t, formTx(ctx, c, w))
	q := reviewCommand(ctx, c)
	q.Action = "TO_PROXY"
	require.Error(t, reviewTx(ctx, c, q))
	q.Reason = 87
	require.NoError(t, reviewTx(ctx, c, q))
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	require.Equal(t, "PROXY", d.FillMode)
	require.Equal(t, q.Target.Epoch+1, d.FillEpoch)
	// 旧写入者即便知道新版本也不能冒充代录人。
	w.Target = formTarget(d)
	w.Values = map[string]int64{"phone": 70}
	require.Error(t, formTx(ctx, c, w))
	assertSwitch(t, ctx, c, q)
}

// assertSwitch 旧姓名的引用和来源仍在，重新交本人后原代录记录仍在。
func assertSwitch(t *testing.T, ctx context.Context, c *ent.Client, q EntryReviewCommand) {
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	var content FormContent
	require.NoError(t, json.Unmarshal(d.Form, &content))
	require.Equal(t, int64(501), content.Fields["name"].Ref)
	require.Equal(t, int64(87), content.Reason)
	require.Equal(t, q.Binding, content.ProxyBy)
	require.True(t, q.At.Equal(*content.ProxyAt))
	q.Target, q.Action, q.Reason = formTarget(d), "TO_SELF", 0
	require.NoError(t, reviewTx(ctx, c, q))
	after := c.HcmPerDocket.Query().OnlyX(ctx)
	require.Equal(t, "SELF", after.FillMode)
	require.Equal(t, d.FillEpoch+1, after.FillEpoch)
	require.JSONEq(t, string(d.Form), string(after.Form))
}

// seedItemProof 不以虚构编号代替原单经办人已留的同版证据。
func seedItemProof(ctx context.Context, c *ent.Client, q EntryReviewCommand, ids ...int64) {
	for _, id := range ids {
		seededReviewProof(ctx, c, q.Target.Revision, ReviewClaim{Proof: id, Book: q.Book, Member: q.Member, Binding: q.Binding, Actor: q.Actor})
	}
}

// reviewedProxy 手工核验两项后，只有重拍相关项应失效。
func reviewedProxy(t *testing.T, ctx context.Context, c *ent.Client) SecretRepo {
	s := proxyStore36(t, ctx, c)
	q := reviewCommand(ctx, c)
	q.Action, q.Reason = "TO_PROXY", 87
	require.NoError(t, reviewTx(ctx, c, q))
	q = reviewCommand(ctx, c)
	q.Action = "PROXY_SUBMIT"
	s.proxyUpload36(t, ctx, &q)
	require.NoError(t, reviewTx(ctx, c, q))
	q = reviewCommand(ctx, c)
	q.Action = "CHECK"
	// 逐项核验时必须使用当前实际经办的凭据。
	seedItemProof(ctx, c, q, 9, 10, 31)
	q.Items = []EntryItemDecision{{Key: "identity.number", Proof: 9, Generation: 1, Pass: true}, {Key: "phone", Proof: 10, Generation: 1, Pass: true}}
	require.NoError(t, reviewTx(ctx, c, q))
	q.Target = reviewCommand(ctx, c).Target
	require.Error(t, reviewTx(ctx, c, q))
	return s
}

// TestPER0036AccessGuard 用真实取消和到期动作取得两种关闭状态，均不得恢复写入。
func TestPER0036AccessGuard(t *testing.T) {
	ctx, c, _ := formFixture(t)
	a := c.HcmPerEntryAccess.Query().OnlyX(ctx)
	q := reviewCommand(ctx, c)
	q.Action, q.Reason = "TO_PROXY", 87
	k := EntryExpiry{Tenant: uint32(a.TenantID), User: uint32(a.UserID), Epoch: a.Epoch, Access: a.ID, Version: a.Version, Command: 26, At: q.At}
	workingAlias23(ctx, c, "employee", "UTC")
	for i, state := range []string{"CANCELLED", "INVALID"} {
		tx, err := c.Tx(ctx)
		require.NoError(t, err)
		// 沿用取消及到期任务的真实入口状态。
		change := []func(context.Context, *ent.Tx, EntryExpiry) error{CancelEntry, ExpireEntry}
		require.NoError(t, change[i](ctx, tx, k))
		require.NoError(t, tx.Commit())
		require.Equal(t, state, c.HcmPerEntryAccess.GetX(ctx, a.ID).State)
		require.Error(t, reviewTx(ctx, c, q))
		k.Version++
		k.At, k.Command = k.At.Add(30*24*time.Hour), k.Command+1
	}
}

// TestPER0036ReadOnlyAccess 经办办理自有权限，本人只读不阻断核验。
func TestPER0036ReadOnlyAccess(t *testing.T) {
	ctx, c, _ := formFixture(t)
	a := c.HcmPerEntryAccess.Query().OnlyX(ctx)
	// 本人仍只读，整条代录、提交和逐项核验链均可办理。
	c.HcmPerEntryAccess.UpdateOne(a).SetState("READ_ONLY").ExecX(ctx)
	reviewedProxy(t, ctx, c)
	require.Equal(t, "READ_ONLY", c.HcmPerEntryAccess.GetX(ctx, a.ID).State)
}

// TestPER0036Invalidate 换图只撤回关联结论，电话和原按项证据继续保留。
func TestPER0036Invalidate(t *testing.T) {
	ctx, c, _ := formFixture(t)
	s := reviewedProxy(t, ctx, c)
	require.Equal(t, int64(2), c.HcmPerDocket.Query().OnlyX(ctx).MatchEpoch)
	q := reviewCommand(ctx, c)
	q.Action = "PROXY_SAVE"
	s.proxyUpload36(t, ctx, &q)
	stale := q
	stale.OwnerEpoch++
	require.Error(t, reviewTx(ctx, c, stale))
	require.NoError(t, reviewTx(ctx, c, q))
	require.Error(t, reviewTx(ctx, c, q))
	// 换图只升一代，未受影响的电话核验仍可沿用。
	assertReviewImpact(t, ctx, c, q)
}

// assertReviewImpact 历史核验记录仍保留原核对人和凭据。
func assertReviewImpact(t *testing.T, ctx context.Context, c *ent.Client, q EntryReviewCommand) {
	statuses := map[string]string{}
	for _, item := range c.HcmPerReview.Query().AllX(ctx) {
		statuses[item.ObjectKey] = item.State
		require.Equal(t, q.Actor, item.ActorKey)
		require.NotNil(t, item.ProofID)
	}
	require.Equal(t, map[string]string{"identity.number": "INVALID", "phone": "PASSED"}, statuses)
	require.Equal(t, int64(3), c.HcmPerDocket.Query().OnlyX(ctx).MatchEpoch)
}

// TestPER0036Return 退回两项都需逐项留因，只重开这两项的本人填写资格。
func TestPER0036Return(t *testing.T) {
	ctx, c, w := formFixture(t)
	w.Submit, w.Truth = true, 61
	require.NoError(t, formTx(ctx, c, w))
	q := reviewCommand(ctx, c)
	q.Action = "CHECK"
	seedItemProof(ctx, c, q, 3, 4)
	q.Items = []EntryItemDecision{{Key: "phone", Proof: 3, Reason: 31, Generation: 1}, {Key: "identity.photo", Proof: 4, Generation: 1}}
	require.Error(t, reviewTx(ctx, c, q))
	require.Zero(t, c.HcmPerReview.Query().CountX(ctx))
	// 逐项齐备才整体退回本人。
	q.Items[1].Reason = 32
	require.NoError(t, reviewTx(ctx, c, q))
	row := c.HcmPerDocket.Query().OnlyX(ctx)
	assertReviewReturns(t, row, q.Target)
}

// assertReviewReturns 逐项给出原因，填写代提升后仅允许这两项。
func assertReviewReturns(t *testing.T, row *ent.HcmPerDocket, target FormTarget) {
	require.Equal(t, "SUPPLEMENT", row.Stage)
	require.Equal(t, target.Epoch+1, row.FillEpoch)
	f, err := decodeForm(row)
	require.NoError(t, err)
	require.Equal(t, int64(31), f.Content.Returns["phone"].Reason)
	require.Equal(t, int64(32), f.Content.Returns["identity.photo"].Reason)
	require.ElementsMatch(t, []string{"phone", "identity.photo"}, f.Allowed)
}

// TestPER0036ReviewScope 即使旧数据存在误挂修订的异账套记录，也不能按修订号跨账套失效。
func TestPER0036ReviewScope(t *testing.T) {
	ctx, c, _ := formFixture(t)
	s := reviewedProxy(t, ctx, c)
	q := reviewCommand(ctx, c)
	other := c.HcmPerReview.Create().SetTenantID(q.Tenant).SetBookID(q.Book + 1).SetRevisionID(q.Target.Revision).
		SetKind("FIELD").SetGeneration(30).SetObjectKey("identity.number").SetState("PASSED").SetBasisDigest(q.Digest).
		SetActorKey("other").SetMemberID(8).SetBindingID(9).SetCommandID(21).SaveX(ctx)
	q.Action = "PROXY_SAVE"
	s.proxyUpload36(t, ctx, &q)
	require.NoError(t, reviewTx(ctx, c, q))
	after := c.HcmPerReview.GetX(ctx, other.ID)
	require.Equal(t, "PASSED", after.State)
	require.Equal(t, other.Version, after.Version)
}

// TestPER0036Concurrent 换照片和核照片竞争同一版，只有先锁住当前稿的一方能提交。
func TestPER0036Concurrent(t *testing.T) {
	ctx, c, _ := formFixture(t)
	s := reviewedProxy(t, ctx, c)
	change := reviewCommand(ctx, c)
	check := change
	change.Action = "PROXY_SAVE"
	s.proxyUpload36(t, ctx, &change)
	check.Action, check.Command, check.Items = "CHECK", 23, []EntryItemDecision{{Key: "identity.photo", Generation: 1, Proof: 31, Pass: true}}
	results := make(chan error, 2)
	go func() { results <- reviewTx(ctx, c, change) }()
	go func() { results <- reviewTx(ctx, c, check) }()
	// 胜者不固定，版本只许前进一次。
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	require.NoError(t, a)
	require.Error(t, b)
	require.Equal(t, change.Target.Version+1, c.HcmPerDocket.Query().OnlyX(ctx).Version)
}

// TestPER0036SwitchScope 局部授权经办切换两次，仍可交回本人填写完整原单。
func TestPER0036SwitchScope(t *testing.T) {
	f := EntryForm{Mode: "SELF", Stage: "FILL", Allowed: []string{"phone", "bank.name", "bank.number"}}
	q := EntryReviewCommand{Action: "TO_PROXY", Permitted: []string{"phone"}, Reason: 7}
	require.NoError(t, q.switchWriter(&f))
	q.Action, q.Reason = "TO_SELF", 0
	require.NoError(t, q.switchWriter(&f))
	require.True(t, f.CanEdit("bank.number"))
	// 补交只按本步退补项重建，不能借切换开放别的字段。
	f.Stage = "SUPPLEMENT"
	f.Allowed = []string{"phone"}
	f.Content.Returns = map[string]FormReturn{"bank.name": {Reason: 8}, "phone": {ReadOnly: true, Edition: 2}}
	q.Action, q.Reason = "TO_PROXY", 7
	require.NoError(t, q.switchWriter(&f))
	require.ElementsMatch(t, []string{"bank.name"}, f.Allowed)
}
