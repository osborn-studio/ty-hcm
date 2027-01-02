// 原来一位管理员就能办成的两个入口都要拒绝，只保留两种说明过的例外。
package server_test

import (
	"context"
	"crypto/rand"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// failEvent 第几次写业务记录时模拟一次存储故障，之后恢复正常。
func failEvent(f *fixture, nth int32) {
	var count atomic.Int32
	f.db.Client.HcmEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if count.Add(1) == nth {
				return nil, errors.New("模拟业务记录存储故障")
			}
			return next.Mutate(ctx, m)
		})
	})
}

// linkPerson 用核对通过时的同一个写入函数建立关联，供其他用例准备数据。已有关联时按换人办理。
func linkPerson(t *testing.T, f *fixture, user uint32, person string) accounts.Impact {
	t.Helper()
	a, out := linkActor(t, f), accounts.Impact{}
	err := roles.New(f.db.Client).WithAccounts(t.Context(), a, roles.AccountOperation{TargetID: user, Write: true, Run: func(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		ctx = viewer.NewSystemViewerContext(ctx)
		c := accounts.Change{ID: user, ExpectedVersion: tx.HcmAccountEpoch.GetX(ctx, int64(user)).Version, Action: "BIND", RequestKey: rand.Text(), Reason: "测试准备数据", PersonKey: person}
		if openBinding(ctx, tx, user) {
			c.Action = "REBIND"
		}
		e := roles.Editor{Actor: a, Tx: tx, AccountSnapshot: v, Digest: c.RequestKey}
		who := accounts.Person{TenantID: a.TenantID, PersonKey: person, Name: "合成人员", EvidenceRef: "test-link"}
		var err error
		if out, err = accounts.ApplyReviewed(ctx, e, accounts.Reviewed{Change: c, Person: who, Review: accounts.Review{Application: 1, Submitter: a.UserID, Reviewer: a.UserID + 1}}); err != nil {
			return err
		}
		return tx.HcmTenantGuard.UpdateOneID(int64(a.TenantID)).AddVersion(1).Exec(ctx)
	}})
	require.NoError(t, err)
	return out
}

// linkActor 当前登录的管理员，身份和所选账套与接口一样从登录会话取得。
func linkActor(t *testing.T, f *fixture) roles.Actor {
	t.Helper()
	a, err := f.auth.Resolve(t.Context(), f.token)
	require.NoError(t, err)
	require.True(t, a.Admin && a.SelectionEnabled, "准备数据须使用选账版的管理员登录")
	return roles.Actor{TenantID: a.TenantID, BookID: a.BookID, MembershipID: a.MembershipID, UserID: a.UserID, Epoch: a.Epoch,
		Admin: true, RequireShared: true, SelectionEnabled: true, Choice: a.Choice}
}

// TestPERPersonLinkOldPaths T15：账号管理页和用户编辑页都不能一人办成关联或换人，预览就拒绝。
func TestPERPersonLinkOldPaths(t *testing.T) {
	e := newLinkEnv(t)
	registerPerson(t, "paper-1")
	registerPerson(t, "paper-2")
	id, _ := e.account(t, "worker_a", "合成甲")
	before := e.state(t)
	e.oldPathsClosed(t, id, "BIND", "paper-1")
	// 开户时顺带对人同样拒绝，也不会留下账号。
	users := e.db.Client.User.Query().CountX(viewer.NewSystemViewerContext(t.Context()))
	in := editorInput(t, e.fixture)
	in["personKey"] = "paper-1"
	linkDenied(t, e.fixture, editorPath+"/preview", in, "409 ACCOUNT_LINK_REVIEW")
	linkDenied(t, e.fixture, editorPath+"/apply", in, "409 ACCOUNT_LINK_REVIEW")
	require.Equal(t, users, e.db.Client.User.Query().CountX(viewer.NewSystemViewerContext(t.Context())))
	require.Equal(t, before, e.state(t))
	// 已有关联的人也不能由一位管理员换掉。
	linkPerson(t, e.fixture, id, "paper-1")
	before = e.state(t)
	e.oldPathsClosed(t, id, "REBIND", "paper-2")
	require.Equal(t, before, e.state(t))
	// 解除关联、停用和启用照旧。
	for _, action := range []string{"UNBIND", "DISABLE", "ENABLE"} {
		editorAction(t, e.fixture, float64(id), action)
	}
	require.NotNil(t, e.bindings(t, id)[0].EndedAt)
}

// oldPathsClosed 两个旧入口用同一个固定原因拒绝。
func (e *linkEnv) oldPathsClosed(t *testing.T, user uint32, action, person string) {
	t.Helper()
	in := actionInput(detail(t, e.fixture, object{"id": float64(user)}), action)
	in["personKey"] = person
	linkDenied(t, e.fixture, previewPath, in, "409 ACCOUNT_LINK_REVIEW")
	edit := editExisting(t, e.fixture, float64(user))
	edit["identityAction"], edit["personKey"] = action, person
	linkDenied(t, e.fixture, editorPath+"/preview", edit, "409 ACCOUNT_LINK_REVIEW")
	linkDenied(t, e.fixture, editorPath+"/apply", edit, "409 ACCOUNT_LINK_REVIEW")
}

// TestPERPersonLinkOnlyAdmin T16：只有一位管理员时，可以为授权目录已登记的第二位管理员对人，其他情况都不行。
func TestPERPersonLinkOnlyAdmin(t *testing.T) {
	f := personnelFixture(t, linkItems)
	e := &linkEnv{fixture: f}
	catalog(t, f, "link")
	registerPerson(t, "paper-1")
	e.firstAdmin(t)
	id, _ := e.account(t, "second_admin", "第二管理员")
	// 没有登记、登记的是别的账号、登记的是别的人，都不能走例外。
	e.oldPathsClosed(t, id, "BIND", "m2")
	registerManager(t, id, "m2")
	e.oldPathsClosed(t, id, "BIND", "paper-1")
	other, _ := e.account(t, "worker_a", "合成甲")
	e.oldPathsClosed(t, other, "BIND", "m2")
	linkPerson(t, f, other, "m2")
	e.oldPathsClosed(t, id, "BIND", "m2")
	editorAction(t, f, float64(other), "UNBIND")
	in := editExisting(t, f, float64(id))
	in["identityAction"], in["personKey"] = "BIND", "m2"
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	require.Equal(t, "m2", e.bindings(t, id)[0].PersonKey)
	// 例外只用于第一次对人，换人仍要核对。
	editCatalog(t, func(c object) { c["managers"].([]any)[1].(object)["personKey"] = "paper-1" })
	e.oldPathsClosed(t, id, "REBIND", "paper-1")
}

// TestPERPersonLinkSecondAdmin T16：已经有第二位管理员可以核对时，授权目录登记的人也不能再一人办成。
func TestPERPersonLinkSecondAdmin(t *testing.T) {
	e := newLinkEnv(t)
	registerPerson(t, "paper-1")
	id, _ := e.account(t, "third_admin", "第三管理员")
	registerManager(t, id, "paper-1")
	e.oldPathsClosed(t, id, "BIND", "paper-1")
	require.Empty(t, e.bindings(t, id))
}

// openBinding 账号此刻是否已有关联。
func openBinding(ctx context.Context, tx *ent.Tx, user uint32) bool {
	return tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(user)), hcmpersonbinding.EndedAtIsNil()).ExistX(ctx)
}
