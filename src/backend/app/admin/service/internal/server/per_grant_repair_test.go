// 存量待核必须由两个不同的原账套管理人独立复核，不能由登录账号猜测。
package server_test

import (
	"context"
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// sourceOperations 直接调用真实平台内部服务，不建立测试授权旁路。
type sourceOperations interface {
	ProposeGrantSource(context.Context, roles.Actor, allocation.SourceRequest) (int64, error)
	ConfirmGrantSource(context.Context, roles.Actor, allocation.SourceRequest, int64) error
	ReceiveDelegation(context.Context, roles.Actor, allocation.DelegationFact) (int64, error)
}

// sourceStore 从夹具数据库取得平台授权服务及实际初始管理身份。
func sourceStore(t *testing.T, f *fixture) (sourceOperations, roles.Actor) {
	t.Helper()
	db, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	a := db.HcmAssignment.Query().Where(hcmassignment.BindingIDIsNil()).OnlyX(ctx)
	service, ok := any(allocation.New(db, roles.New(db))).(sourceOperations)
	require.True(t, ok, "平台尚无待核补件和委托受理入口")
	return service, sourceActor(t, f, uint32(a.AssignedBy))
}

// sourceActor 取当前实际成员、账套和账号代次，管理资格须在服务内复验。
func sourceActor(t *testing.T, f *fixture, id uint32) roles.Actor {
	t.Helper()
	db, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	book := db.HcmBook.Query().OnlyX(ctx)
	member := db.Membership.Query().Where(membership.UserID(id)).OnlyIDX(ctx)
	return roles.Actor{TenantID: uint32(book.TenantID), BookID: book.ID, MembershipID: member, UserID: id,
		Epoch: db.HcmAccountEpoch.GetX(ctx, int64(id)).Version, Admin: true}
}

// sourceAccount 服务端目录已登记的第二位合成人员。
func sourceAccount(t *testing.T, f *fixture) any {
	t.Helper()
	in := editorInput(t, f)
	in["personKey"] = "m2"
	in["directory"].(object)["data"].(object)["username"] = "source_worker"
	f.call(t, editorPath+"/preview", in, 200)
	return f.call(t, editorPath+"/apply", in, 200)["id"]
}

// TestPERGrantRepair 不允许同人核准、冒名换件或并发写出两份。
func TestPERGrantRepair(t *testing.T) {
	f := templateFixture(t)
	secondManager(t, f)
	id := sourceAccount(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	db, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmDirectGrant.Query().OnlyX(ctx)
	old := pendingSource(t, f, grantbasis.Direct, row.ID)
	s, first := sourceStore(t, f)
	next := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey("m1")).OnlyX(ctx)
	second := sourceActor(t, f, uint32(next.UserID))
	q := allocation.SourceRequest{Kind: grantbasis.Direct, Row: row.ID, Version: row.Version, User: uint32(row.UserID), Binding: row.BindingID,
		Key: rand.Text(), Evidence: grantbasis.Evidence{Proof: "review-1", Independent: true}}
	// 原申请在双人核实之前始终待核，申请人不能自核。
	review := sourceReview{s, first, second, q}
	review.exercise(t, f)
	require.NotNil(t, db.HcmPerGrantBasis.GetX(ctx, old.ID).EndAt)
	require.Equal(t, 1, db.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.BindingID(row.BindingID), hcmpergrantbasis.State("INDEPENDENT")).CountX(ctx))
}

// sourceReview 申请和核对共用同一份核准意图。
type sourceReview struct {
	s             sourceOperations         // 实际平台服务
	first, second roles.Actor              // 原账套独立管理员
	q             allocation.SourceRequest // 待核原件
}

// exercise 双核对具体原件及内容负责，重试即使并发也只能产生同一结果。
func (r sourceReview) exercise(t *testing.T, f *fixture) {
	t.Helper()
	ctx := t.Context()
	id, err := r.s.ProposeGrantSource(ctx, r.first, r.q)
	require.NoError(t, err)
	again, err := r.s.ProposeGrantSource(ctx, r.first, r.q)
	require.NoError(t, err)
	require.Equal(t, id, again)
	require.Error(t, r.s.ConfirmGrantSource(ctx, r.first, r.q, id))
	wrong := r.q
	wrong.Evidence.Proof = "not-the-same"
	require.Error(t, r.s.ConfirmGrantSource(ctx, r.second, wrong, id))
	require.Nil(t, pendingSource(t, f, grantbasis.Direct, r.q.Row).EndAt)
	// 并发重试只能得到同一笔结果。
	ch := make(chan error, 2)
	for range 2 {
		go func() { ch <- r.s.ConfirmGrantSource(ctx, r.second, r.q, id) }()
	}
	require.NoError(t, <-ch)
	require.NoError(t, <-ch)
}

// grantParty 返回核准对象的当前绑定，防止跨人员借用。
func grantParty(t *testing.T, f *fixture, key string) allocation.GrantParty {
	t.Helper()
	b := f.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey(key)).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	return allocation.GrantParty{User: uint32(b.UserID), Binding: b.ID}
}

// TestPERGrantDelegate 核实委托双方，兼容期先保留待核凭据，换版和提前撤销不覆盖旧原件。
func TestPERGrantDelegate(t *testing.T) {
	f := personnelFixture(t, approvalItems)
	id, _ := bindEditor(t, f)
	second := sourceAccount(t, f)
	perDirect(t, f, id, "approve")
	perDirect(t, f, second, "approve")
	s, actor := sourceStore(t, f)
	start := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
	q := allocation.DelegationFact{Key: rand.Text(), Principal: grantParty(t, f, "m1"), Delegate: grantParty(t, f, "m2"),
		Business: "PER", Node: "approve", Scope: []string{"a"}, From: start, Until: start.Add(time.Hour), Source: "case-8", Edition: "v1", Approval: "decision-8"}
	// 正确的受托人不能掩盖过期或错误的委托方身份。
	bad := q
	bad.Principal.Binding = q.Delegate.Binding
	_, err := s.ReceiveDelegation(t.Context(), actor, bad)
	require.Error(t, err)
	require.Zero(t, f.db.Client.HcmDelegation.Query().CountX(viewer.NewSystemViewerContext(t.Context())))
	reviewDelegation(t, f, sourceReview{s: s, first: actor}, q)
}

// reviewDelegation 已批准的预约换版追加原件，撤销后两份原件均不可复用。
func reviewDelegation(t *testing.T, f *fixture, r sourceReview, q allocation.DelegationFact) {
	t.Helper()
	db, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	id, err := r.s.ReceiveDelegation(t.Context(), r.first, q)
	require.NoError(t, err)
	old := pendingSource(t, f, grantbasis.Delegation, id)
	// 预约生效点仍须使用当时批准的原件。
	require.Equal(t, 1, compareDelegates(t, f, q.From))
	q.Key, q.Edition, q.Prior, q.Version = rand.Text(), "v2", id, 1
	q.Evidence = grantbasis.Evidence{Independent: true, Proof: "independent-8"}
	next, err := r.s.ReceiveDelegation(t.Context(), r.first, q)
	require.NoError(t, err)
	require.NotEqual(t, id, next)
	require.NotNil(t, db.HcmPerGrantBasis.GetX(ctx, old.ID).EndAt)
	r.withdrawCompared(t, f, q, next)
}

// withdrawCompared 重试只回新原件，提前撤销仍要关联到这一版。
func (r sourceReview) withdrawCompared(t *testing.T, f *fixture, q allocation.DelegationFact, next int64) {
	t.Helper()
	db, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	again, err := r.s.ReceiveDelegation(t.Context(), r.first, q)
	require.NoError(t, err)
	require.Equal(t, next, again)
	q.Key, q.Prior, q.Withdraw = rand.Text(), next, true
	_, err = r.s.ReceiveDelegation(t.Context(), r.first, q)
	require.NoError(t, err)
	require.NotNil(t, db.HcmDelegation.GetX(ctx, next).RevokedAt)
	require.Zero(t, compareDelegates(t, f, q.From))
	require.Equal(t, 2, db.HcmDelegation.Query().CountX(ctx))
}
