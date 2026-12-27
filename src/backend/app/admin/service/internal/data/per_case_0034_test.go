// 手工发单和代录都走受限开户的原单事务，核验失败时连同投递一起回滚。
package data

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// issueDraft 构造已有原稿，来源仍由经办本人持有。
func issueDraft(ctx context.Context, c *ent.Client) EntryIssue {
	a := entryFixture(ctx, c)
	a.AfterVerified = checkAssociation23
	// 与完整目录使用相同的经办成员和当前绑定关系，不预建员工账号。
	c.Membership.Create().SetID(a.Issuer).SetTenantID(a.Tenant).SetUserID(901).SetIsPrimary(true).ExecX(ctx)
	c.HcmPersonBinding.Create().SetID(7).SetUserID(901).SetPersonKey("issuer").SetBoundAt(a.At).SetEvidenceRef("verified").ExecX(ctx)
	r := c.HcmRevision.Create().SetCaseID(a.Case).SetTenantID(int64(a.Tenant)).SetBookID(a.Book).SetRevisionNo(1).
		SetOwnerMemberID(int64(a.Issuer)).SetOwnerBindingID(7).SetSubjectKey(a.Subject).SetFormKey("entry").SetFormVersion("1").
		SetPayload([]byte("{}")).SetApprovalState("DRAFT").SaveX(ctx)
	return EntryIssue{Registration: a, Store: 2, Binding: 7, Revision: r.ID, Expected: r.Version, Start: "2028-02-29",
		Mode: "SELF", Writable: []string{"name", "phone", "identity.number", "identity.kind"}}
}

// issueTx 模拟上层命令边界，真实事务内调用发单、密封和开户。
func issueTx(ctx context.Context, c *ent.Client, v EntryIssue, seal SealEntry) (int64, error) {
	tx, err := c.Tx(ctx)
	if err != nil {
		return 0, err
	}
	id, err := IssueEntry(ctx, tx, v, seal)
	// 任何失败都回滚，拒绝遗留原单或账号。
	if err != nil {
		if rollback := tx.Rollback(); rollback != nil {
			return 0, rollback
		}
		return 0, err
	}
	return id, tx.Commit()
}

// issueReceipt 只提供已封存引用，不传入金额和原因正文。
func issueReceipt(_ context.Context, _ *ent.Tx, _ int64) (EntryRefs, error) {
	return EntryRefs{Offer: 41}, nil
}

// TestPER0034Direct 直接发起和重放不会创建第二份原单、账号或编制占用。
func TestPER0034Direct(t *testing.T) {
	ctx, c := entryDB(t)
	v := issueDraft(ctx, c)
	v.Registration.Case, v.Revision, v.Expected = 0, 0, 0
	id, err := issueTx(ctx, c, v, issueReceipt)
	require.NoError(t, err)
	// 第二次不得再次密封或写新记录。
	id2, err := issueTx(ctx, c, v, func(context.Context, *ent.Tx, int64) (EntryRefs, error) {
		return EntryRefs{}, errors.New("不应再次封存")
	})
	require.NoError(t, err)
	require.Equal(t, id, id2)
	require.Equal(t, 2, c.HcmCase.Query().CountX(ctx))
	require.Equal(t, 1, c.User.Query().CountX(ctx))
	require.Equal(t, 1, c.HcmPerDelivery.Query().CountX(ctx))
	require.Zero(t, c.HcmPerStaffOwner.Query().CountX(ctx))
	require.Zero(t, c.HcmPerSeat.Query().CountX(ctx))
	assertIssued(t, ctx, c, id)
}

// TestPER0034Replay 不能用缺少办理身份和命令的上下文借同登记读取结果。
func TestPER0034Replay(t *testing.T) {
	ctx, c := entryDB(t)
	v := issueDraft(ctx, c)
	_, err := issueTx(ctx, c, v, issueReceipt)
	require.NoError(t, err)
	v.Registration.Issuer = 0
	_, err = issueTx(ctx, c, v, issueReceipt)
	require.Error(t, err)
	require.Equal(t, 1, c.HcmPerDocket.Query().CountX(ctx))
}

// assertIssued 本人填写资格与原单相连，发单不送审。
func assertIssued(t *testing.T, ctx context.Context, c *ent.Client, id int64) {
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	require.Equal(t, id, d.CaseID)
	require.Equal(t, "FILL", d.Stage)
	require.Equal(t, "SELF", d.FillMode)
	require.NotEmpty(t, *d.WriterRef)
	require.Equal(t, "2028-02-29", d.EffectiveOn.Format(time.DateOnly))
	// 原单只挂受控引用。
	require.JSONEq(t, `{"offer":"41"}`, string(d.Form))
	require.Equal(t, "DRAFT", c.HcmRevision.GetX(ctx, d.RevisionID).ApprovalState)
	require.Nil(t, c.HcmRevision.GetX(ctx, d.RevisionID).SubmittedAt)
}

// TestPER0034Proxy 代录也开户，经办和时间取原单，原因只留引用。
func TestPER0034Proxy(t *testing.T) {
	ctx, c := entryDB(t)
	v := issueDraft(ctx, c)
	v.Mode = "PROXY"
	id, err := issueTx(ctx, c, v, func(context.Context, *ent.Tx, int64) (EntryRefs, error) {
		return EntryRefs{Offer: 42, Reason: 52}, nil
	})
	require.NoError(t, err)
	require.Equal(t, v.Registration.Case, id)
	// 同时核对受控原因、实际经办及时间。
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	require.Equal(t, "PROXY", d.FillMode)
	require.Equal(t, "binding:7", *d.WriterRef)
	expected := fmt.Sprintf(`{"offer":"42","reason":"52","proxyBy":"7","proxyAt":"%s"}`, v.Registration.At.Format(time.RFC3339Nano))
	require.JSONEq(t, expected, string(d.Form))
	require.Equal(t, 1, c.User.Query().CountX(ctx))
	require.Equal(t, 1, c.HcmCase.Query().CountX(ctx))
}

// TestPER0034Rollback 账户冲突、旧版本、封存失败都不得改变待发起稿。
func TestPER0034Rollback(t *testing.T) {
	ctx, c := entryDB(t)
	v := issueDraft(ctx, c)
	stale := v
	stale.Expected++
	_, err := issueTx(ctx, c, stale, issueReceipt)
	require.Error(t, err)
	// 在开户后模拟密封端故障，观察同一事务和回滚。
	rollbackOffer(t, ctx, c, v)
	c.User.Create().SetTenantID(v.Registration.Tenant).SetUsername(v.Registration.Login).SetStatus("NORMAL").ExecX(ctx)
	_, err = issueTx(ctx, c, v, issueReceipt)
	require.ErrorIs(t, err, accountwrite.ErrConflict)
	require.Equal(t, v.Expected, c.HcmRevision.GetX(ctx, v.Revision).Version)
	require.Zero(t, c.HcmPerDocket.Query().CountX(ctx))
	require.Zero(t, c.HcmPerRegistration.Query().CountX(ctx))
}

// rollbackOffer 证实受限账号和通知已经同事务可见，回滚后二者均消失。
func rollbackOffer(t *testing.T, ctx context.Context, c *ent.Client, v EntryIssue) {
	failed := errors.New("合成封存失败")
	_, err := issueTx(ctx, c, v, func(ctx context.Context, tx *ent.Tx, id int64) (EntryRefs, error) {
		require.Equal(t, v.Registration.Case, id)
		require.Equal(t, 1, tx.User.Query().CountX(ctx))
		require.Equal(t, 1, tx.HcmPerDelivery.Query().CountX(ctx))
		return EntryRefs{}, failed
	})
	require.ErrorIs(t, err, failed)
	require.Zero(t, c.User.Query().CountX(ctx))
	require.Zero(t, c.HcmPerDelivery.Query().CountX(ctx))
}

// TestPER0034Existing 续发已有办理稿须核对当前版本，不能另建一份。
func TestPER0034Existing(t *testing.T) {
	ctx, c := entryDB(t)
	v := issueDraft(ctx, c)
	a := v.Registration
	d := c.HcmPerDocket.Create().SetTenantID(int64(a.Tenant)).SetBookID(a.Book).SetCaseID(a.Case).
		SetRootCaseID(a.Case).SetRevisionID(v.Revision).SetKind("ENTRY").SetSubjectKey(a.Subject).SetCompanyKey(a.Company).
		SetOrgID(int64(v.Store)).SetOwnerMember(int64(a.Issuer)).SetOwnerBindingID(v.Binding).SetStage("DRAFT").
		SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(a.BodyDigest).SetForm([]byte("{}")).SaveX(ctx)
	// 过期提交不会先开户，按当前版本重试可继续填写。
	v.DocketVersion = d.Version + 1
	_, err := issueTx(ctx, c, v, issueReceipt)
	require.Error(t, err)
	require.Zero(t, c.User.Query().CountX(ctx))
	v.DocketVersion = d.Version
	id, err := issueTx(ctx, c, v, issueReceipt)
	require.NoError(t, err)
	assertIssued(t, ctx, c, id)
	require.Equal(t, d.Version+1, c.HcmPerDocket.GetX(ctx, d.ID).Version)
}
