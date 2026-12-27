// 同一待核修订并发确认，只有获胜者可以切换各公司共享的整卡。
package data

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"strings"
	"testing"
	"time"
)

// seededReviewProof 既有轻量夹具同样建立同修订、同人的合成凭据行。
func seededReviewProof(ctx context.Context, c *ent.Client, rev int64, k ReviewClaim) {
	c.HcmPerEvidence.Create().SetID(k.Proof).SetTenantID(1).SetBookID(k.Book).SetRevisionID(rev).SetCommandID(1).
		SetMemberID(k.Member).SetBindingID(k.Binding).SetActorKey(k.Actor).SetEventKey("proof-" + k.Actor).SetEdition(k.Proof).
		SetBasis([]byte("{}")).SetDigest(strings.Repeat("d", 64)).ExecX(ctx)
}

// cardCommand 构造第一版在用卡、后一版密文和独立待核修订。
func cardCommand(t *testing.T, ctx context.Context, c *ent.Client) CardCommand {
	in := profileChange(ctx, c, "CARD")
	prior, next := int64(1), int64(2)
	in.Revision = &prior
	old := firstProfile(t, ctx, c, in)
	in.Revision, in.Previous, in.Expected = &next, old.ID, old.Version
	in.At, in.Command = in.At.Add(time.Hour), in.Command+1
	in.Secret = profileSecret(ctx, c, in)
	// 原卡在核对之前仍为唯一现值。
	row := c.HcmPerReview.Create().SetTenantID(in.Tenant).SetBookID(5).SetRevisionID(next).SetKind("CARD").SetObjectKey("card").
		SetGeneration(1).SetState("PENDING").SetBasisDigest(strings.Repeat("b", 64)).SetCommandID(1).SetMemberID(7).SetBindingID(8).SetActorKey("handler").SaveX(ctx)
	require.Nil(t, c.HcmPerProfile.Query().OnlyX(ctx).ActiveUntil)
	k := ReviewClaim{ID: row.ID, Book: row.BookID, Expected: row.Version, Generation: 1, Basis: row.BasisDigest,
		Proof: 41, Member: 11, Binding: 12, Actor: "checker"}
	seededReviewProof(ctx, c, next, k)
	return CardCommand{Adoption: in, Claim: k}
}

// confirmTx 在单独事务提交，失败回滚整笔核对。
func confirmTx(ctx context.Context, c *ent.Client, in CardCommand) error {
	tx, err := c.Tx(ctx)
	if err != nil {
		return err
	}
	if err = ConfirmCard(ctx, tx, in); err != nil {
		if rollback := tx.Rollback(); rollback != nil {
			return rollback
		}
		return err
	}
	return tx.Commit()
}

// TestPER0027Race 核对冲突不覆盖意见、重复生效或只更新一家。
func TestPER0027Race(t *testing.T) {
	ctx, c := entryDB(t)
	in := cardCommand(t, ctx, c)
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- confirmTx(ctx, c, in) }()
	}
	// 不依赖两个事务的实际先后顺序。
	a, b := <-results, <-results
	if a == nil {
		a, b = b, a
	}
	require.NoError(t, b)
	require.ErrorIs(t, a, roles.ErrConflict)
	require.Equal(t, "PASSED", c.HcmPerReview.Query().OnlyX(ctx).State)
	require.Equal(t, 2, c.HcmPerProfile.Query().CountX(ctx))
	next := c.HcmPerProfile.Query().Order(ent.Desc("id")).FirstX(ctx)
	checkProfileUses(t, c, in.Adoption, next)
}

// TestPER0027AfterPass 核对与采用同事务生效，新核对人不得在通过后接手或改写。
func TestPER0027AfterPass(t *testing.T) {
	ctx, c := entryDB(t)
	in := cardCommand(t, ctx, c)
	require.NoError(t, confirmTx(ctx, c, in))
	before := c.HcmPerReview.Query().OnlyX(ctx)
	in.Claim.Actor, in.Claim.Binding, in.Claim.Member = "another", 21, 22
	in.Claim.Expected = before.Version
	require.ErrorIs(t, confirmTx(ctx, c, in), roles.ErrConflict)
	after := c.HcmPerReview.Query().OnlyX(ctx)
	require.Equal(t, "checker", *after.CheckActorKey)
	require.Equal(t, before.Version, after.Version)
	require.Equal(t, 2, c.HcmPerProfile.Query().CountX(ctx))
}

// TestPER0027ProofGuard 不得拿原查看人凭据改用另一身份或委托人。
func TestPER0027ProofGuard(t *testing.T) {
	ctx, c := entryDB(t)
	in := cardCommand(t, ctx, c)
	for _, edit := range []func(*ReviewClaim){
		func(k *ReviewClaim) { k.Actor = "different" }, func(k *ReviewClaim) { k.Principal = "principal" },
		func(k *ReviewClaim) { k.Binding++ }, func(k *ReviewClaim) { k.Member++ }, func(k *ReviewClaim) { k.Proof++ },
	} {
		bad := in
		edit(&bad.Claim)
		require.ErrorIs(t, confirmTx(ctx, c, bad), roles.ErrConflict)
	}
	require.Equal(t, "PENDING", c.HcmPerReview.Query().OnlyX(ctx).State)
}

// TestPER0027Guard 错代、经办代理自核或现值变化，旧卡与待核记录都保持原状。
func TestPER0027Guard(t *testing.T) {
	ctx, c := entryDB(t)
	in := cardCommand(t, ctx, c)
	for _, edit := range []func(*CardCommand){
		func(k *CardCommand) { k.Claim.Principal = "handler" }, func(k *CardCommand) { k.Claim.Generation++ },
		func(k *CardCommand) { k.Adoption.Expected++ }, func(k *CardCommand) { k.Claim.Basis = strings.Repeat("a", 64) },
	} {
		bad := in
		edit(&bad)
		require.Error(t, confirmTx(ctx, c, bad))
	}
	require.Equal(t, "PENDING", c.HcmPerReview.Query().OnlyX(ctx).State)
	require.Nil(t, c.HcmPerProfile.Query().OnlyX(ctx).ActiveUntil)
}
