// 公共账号锁、核对任务实际来源和全部在职用途缺一不可。
package localdb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
)

// reviewer 使用实际核对成员与当前任务代次，保留原始来源行供闭环断言。
func (f entryGuard) reviewer(k data.ReviewClaim, at time.Time) (data.EntryOperator, data.ReviewSource) {
	c, ctx := f.db.Client, f.ctx
	b := c.HcmPersonBinding.GetX(ctx, k.Binding)
	a := roles.Actor{TenantID: f.hr.TenantID, UserID: uint32(b.UserID), MembershipID: uint32(k.Member), BookID: k.Book, Epoch: 1}
	row := c.HcmPerTaskPool.Create().SetTenantID(int64(a.TenantID)).SetBookID(k.Book).SetReviewID(k.ID).SetGeneration(k.Generation).
		SetMemberID(k.Member).SetBindingID(k.Binding).SetActorKey(k.Actor).SetSourceKey("current").SetBasisDigest(k.Basis).SaveX(ctx)
	return data.EntryOperator{Actor: a, Binding: k.Binding, Person: k.Actor, At: at}, data.ReviewSource{Pool: row.ID, Version: row.Version, Key: row.SourceKey, Basis: row.BasisDigest}
}

// cardRequest 对接核验结论，真实图片核看由资料服务提供。
func (f entryGuard) cardRequest(t *testing.T) service.CardApplication {
	t.Helper()
	f.draft.Registration.Subject = "subject"
	in := f.pendingCard(t)
	f.cardDocket(t, in)
	k, a := in.Claim, in.Adoption
	o, pool := f.reviewer(k, a.At)
	ids := []int64{a.Uses[0].Work, a.Uses[1].Work}
	maker := per.ProfileGrant{Action: "requestCard", Actor: "operator", Member: int64(f.hr.MembershipID), Binding: f.draft.Binding, Epoch: 1, Authority: "original", Works: ids}
	scope := service.ProfileContext{Tenant: a.Tenant, Book: k.Book, Revision: *a.Revision, Subject: "subject", Works: ids, Submitter: maker, Basis: k.Basis, Profile: "active"}
	card := service.CardBasis{Scope: scope, Name: "合成人", Photo: 7, Edition: 2}
	g := per.ProfileGrant{Action: "checkCard", Actor: k.Actor, Member: k.Member, Binding: k.Binding, Epoch: 1, Authority: pool.Key, Works: ids}
	check := service.CardCheck{Frozen: card, Current: card, Checker: g, PhotoViewed: true, OwnerConfirmed: true, Recognition: "MATCH"}
	return service.CardApplication{Operator: o, Source: pool, Checks: cardProof27{check: check}, Command: in}
}

// TestPER0027RealPool 错来源、漏公司与未看照片均不抢占任务，真实双连接只有一个胜者。
func TestPER0027RealPool(t *testing.T) {
	f := issuedGuard(t)
	q := f.cardRequest(t)
	f.rejectCardClaims(t, q)
	loser := f.compete(t, func(tx *ent.Tx, id int64) error {
		in := q
		in.Command.Adoption.Command = id
		return in.Confirm(f.ctx, tx)
	}, "other")
	require.ErrorIs(t, loser, roles.ErrConflict)
	require.NotNil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
	require.Equal(t, &q.Source.Key, f.db.Client.HcmPerReview.GetX(f.ctx, q.Command.Claim.ID).SourceKey)
	require.Equal(t, 4, f.db.Client.HcmPerRetention.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}

// rejectCardClaims 错来源、范围、展示及绑定均不能决定，原池仍可供合法竞争。
func (f entryGuard) rejectCardClaims(t *testing.T, q service.CardApplication) {
	t.Helper()
	for _, edit := range []func(*service.CardApplication){
		func(v *service.CardApplication) { v.Source.Version++ },
		func(v *service.CardApplication) { v.Command.Adoption.Uses = v.Command.Adoption.Uses[:1] },
		func(v *service.CardApplication) {
			p := v.Checks.(cardProof27)
			p.check.PhotoViewed = false
			v.Checks = p
		},
		func(v *service.CardApplication) { p := v.Checks.(cardProof27); p.check.Checker.Binding++; v.Checks = p },
	} {
		// 每种错误都从同一合法申请独立构造。
		bad := q
		edit(&bad)
		require.Error(t, f.write(func(tx *ent.Tx) error { return bad.Confirm(f.ctx, tx) }))
	}
	require.Nil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
}
