// PostgreSQL 验证当面发行、消费与绑定升代在一个平台事务完成。
package data

import (
	"context"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
	"golang.org/x/crypto/bcrypt"
)

// activationFixture 首次发单不产生正常密码。
func activationFixture(t *testing.T) (context.Context, *ent.Client, Activation) {
	ctx, c := entryDB(t)
	in := entryFixture(ctx, c)
	acceptEntry(t, ctx, c, in)
	u := c.User.Query().OnlyX(ctx)
	return ctx, c, Activation{Tenant: in.Tenant, User: u.ID, Operator: 3, Command: 14, At: in.At, Expires: in.At.Add(time.Hour),
		Epoch: 1, Subject: in.Subject, Proof: "in-person"}
}

// issueForEntry 仅测试平台直接向本人交付的单次票据。
func issueForEntry(t *testing.T, ctx context.Context, c *ent.Client, a Activation) ActivationTicket {
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	ticket, err := IssueActivation(ctx, tx, a)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.NotEmpty(t, ticket.Token)
	return ticket
}

// TestPER0024Issue 发行只存摘要，重发撤前件，历史不带口令。
func TestPER0024Issue(t *testing.T) {
	ctx, c, a := activationFixture(t)
	first := issueForEntry(t, ctx, c, a)
	a.Command++
	next := issueForEntry(t, ctx, c, a)
	require.NotEqual(t, first.Token, next.Token)
	require.Equal(t, int64(2), next.Number)
	k := c.UserCredential.Query().OnlyX(ctx)
	require.NotEqual(t, next.Token, *k.ActivateTokenHash)
	require.Nil(t, k.Credential)
	require.Equal(t, "UNVERIFIED", string(*k.Status))
	require.Equal(t, 3, c.HcmPerActivation.Query().CountX(ctx))
}

// TestPER0024Impostor 伪造主体、空核实依据及旧代次均拒绝。
func TestPER0024Impostor(t *testing.T) {
	ctx, c, a := activationFixture(t)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	// 不向未核人员交付任何票据。
	for _, edit := range []func(*Activation){
		func(v *Activation) { v.Subject = "other" }, func(v *Activation) { v.Epoch++ }, func(v *Activation) { v.Proof = "" },
		func(v *Activation) { v.Expires = v.At },
	} {
		candidate := a
		edit(&candidate)
		ticket, err := IssueActivation(ctx, tx, candidate)
		require.Error(t, err)
		require.Empty(t, ticket.Token)
	}
	require.NoError(t, tx.Rollback())
}

// consumeForEntry 由独立连接竞争消费，同一票据最多提交一次。
func consumeForEntry(ctx context.Context, c *ent.Client, a Activation, ticket ActivationTicket) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.MinCost)
	if err != nil {
		return err
	}
	tx, err := c.Tx(ctx)
	if err != nil {
		return err
	}
	// 失败保留原票据与代次。
	if err = ConsumeActivation(ctx, tx, ActivationUse{Verified: a, Ticket: ticket, PasswordHash: string(hash)}); err != nil {
		if rollback := tx.Rollback(); rollback != nil {
			return rollback
		}
		return err
	}
	return tx.Commit()
}

// TestPER0024Consume 过期、重发及冒领拒绝，双消费只有一次提交。
func TestPER0024Consume(t *testing.T) {
	ctx, c, a := activationFixture(t)
	old := issueForEntry(t, ctx, c, a)
	a.Command++
	ticket := issueForEntry(t, ctx, c, a)
	a.Command++
	a.Operator = a.User
	// 旧票、过期票在进入并发场景前一律无效。
	require.Error(t, consumeForEntry(ctx, c, a, old))
	expired := a
	expired.At = a.Expires
	require.Error(t, consumeForEntry(ctx, c, expired, ticket))
	stolen := a
	stolen.Operator++
	require.Error(t, consumeForEntry(ctx, c, stolen, ticket))
	raceEntry(t, c, a, ticket)
	verifyActivation(t, ctx, c, a)
}

// raceEntry 两个独立事务使用同一票据。
func raceEntry(t *testing.T, c *ent.Client, a Activation, ticket ActivationTicket) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- consumeForEntry(ctx, c, a, ticket) }()
	}
	first, second := <-results, <-results
	require.NotEqual(t, first == nil, second == nil)
	require.True(t, ent.IsNotFound(first) || ent.IsNotFound(second))
}

// verifyActivation 响应丢失只读消费状态，不再次生成凭据。
func verifyActivation(t *testing.T, ctx context.Context, c *ent.Client, a Activation) {
	used, err := ActivationUsed(ctx, c, a, 2)
	require.NoError(t, err)
	require.True(t, used)
	require.Equal(t, "NORMAL", string(*c.User.Query().OnlyX(ctx).Status))
	require.Equal(t, int64(2), c.HcmAccountEpoch.Query().OnlyX(ctx).Version)
	k := c.UserCredential.Query().OnlyX(ctx)
	require.NotNil(t, k.ActivateTokenUsedAt)
	require.Nil(t, k.ActivateTokenHash)
	require.NotNil(t, k.Credential)
	// 身份原关联作废而非原地改写。
	rows := c.HcmPerEntryAccess.Query().Order(ent.Asc("id")).AllX(ctx)
	require.Len(t, rows, 2)
	require.Equal(t, "INVALID", rows[0].State)
	require.Equal(t, "WRITABLE", rows[1].State)
	require.Equal(t, c.HcmPersonBinding.Query().OnlyX(ctx).ID, *rows[1].BindingID)
	require.Equal(t, int64(2), rows[1].Epoch)
}
