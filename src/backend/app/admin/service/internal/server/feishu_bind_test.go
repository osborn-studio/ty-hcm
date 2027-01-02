// 首次绑定、口令次数、并发绑定和本人解绑，全部走真实 HTTP 和 PostgreSQL。
package server_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/app/admin/service/internal/feishu/feishutest"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestFeishuBind 首次绑定成功并登录，以后直接进入；身份与口令登录相同，账号和权限数据逐字不变。
func TestFeishuBind(t *testing.T) {
	f := withFeishu(t, enterpriseFixture(t))
	before, id := f.rights(t), openIDFor()
	byPassword := f.profile(t, f.token)
	require.Equal(t, byPassword, f.profile(t, f.bound(t, id, f.login)))
	// 第二次打开不再经过绑定页。
	code, out := f.open(t, id)
	require.Equal(t, 200, code)
	require.Equal(t, "SIGNED_IN", out["outcome"])
	require.Equal(t, byPassword, f.profile(t, out["tokens"].(object)["access_token"]))
	require.Equal(t, before, f.rights(t))
	rows := f.links(t)
	require.Len(t, rows, 1)
	// 记录的列与设计附录 B 一致，不是主凭据，也不保存任何飞书令牌。
	require.Equal(t, []string{"ENTERPRISE_SSO", "SSO_TOKEN", "feishu-" + feishu.Digest(feishutest.AppID)[:12], id, id},
		[]string{string(*rows[0].IdentityType), string(*rows[0].CredentialType), *rows[0].Provider, *rows[0].ProviderAccountID, *rows[0].Identifier})
	require.False(t, *rows[0].IsPrimary)
	require.Nil(t, rows[0].Credential)
	events := f.events(t, feishu.ActionBind)
	require.Len(t, events, 1)
	require.Equal(t, "COMPLETED", events[0].Outcome)
	require.Contains(t, string(events[0].Details), feishu.Digest(id))
	require.NotContains(t, string(events[0].Details), id)
}

// TestFeishuBindAttempts 口令错 5 次后凭据作废，正确口令也不能再用；没有账号、口令错误、账号停用的返回完全相同。
func TestFeishuBindAttempts(t *testing.T) {
	f := withFeishu(t, enterpriseFixture(t))
	login, disabled := f.member(t, "hr_a")
	f.db.Client.User.Update().Where(user.ID(disabled)).SetStatus("DISABLED").ExecX(viewer.NewSystemViewerContext(t.Context()))
	wrong := object{"username": "operator", "password": encoded24(t, f.fixture, "wrong-password")}
	missing := object{"username": "nobody", "password": f.login["password"]}
	id := openIDFor()
	ticket := f.ticket(t, id)
	for n, try := range []object{wrong, missing, login, wrong, missing} {
		code, out := f.bind(ticket, try)
		require.Equal(t, 403, code)
		require.Equal(t, "FEISHU_BIND_REFUSED", out["reason"])
		// 剩余次数逐次减少，最后一次提示重新打开。
		left := string(rune('4' - n))
		require.Equal(t, object{"attempts": left}, out["metadata"])
		require.Contains(t, []string{"账号或口令不对。还可以再试 " + left + " 次", "账号或口令不对。次数已用完，请重新从飞书打开"}, out["message"])
	}
	code, out := f.bind(ticket, f.login)
	require.Equal(t, 403, code)
	require.Equal(t, "FEISHU_TICKET_INVALID", out["reason"])
	require.Empty(t, f.links(t))
	checkLimitRecord(t, f, id)
}

// checkLimitRecord 达到上限留一条业务记录，不写试过的账号名和飞书编号原文。
func checkLimitRecord(t *testing.T, f *feishuBook, id string) {
	t.Helper()
	events := f.events(t, feishu.ActionBindRefused)
	require.Len(t, events, 1)
	require.Equal(t, feishu.ReasonPassword, *events[0].ReasonCode)
	require.NotContains(t, string(events[0].Details)+events[0].ObjectKey+events[0].ActorKey, "operator")
	require.NotContains(t, string(events[0].Details)+events[0].ObjectKey, id)
}

// race 两个提交同时开始，返回各自的状态码和原因码。
func race(first, second func() (int, object)) ([]int, []any) {
	codes, reasons, start := make([]int, 2), make([]any, 2), make(chan struct{})
	var wait sync.WaitGroup
	for n, run := range []func() (int, object){first, second} {
		wait.Add(1)
		// 各自写自己的位置，不共享结果。
		go func() {
			defer wait.Done()
			<-start
			code, out := run()
			codes[n], reasons[n] = code, out["reason"]
		}()
	}
	// 两边都已启动再放行。
	close(start)
	wait.Wait()
	return codes, reasons
}

// TestFeishuBindSameFeishu 同一个飞书编号同时绑两个账号，只有一个成功，另一个说明已被占用并留记录。
func TestFeishuBindSameFeishu(t *testing.T) {
	f := withFeishu(t, enterpriseFixture(t))
	login, _ := f.member(t, "hr_a")
	for round := range 5 {
		id := openIDFor()
		one, two := f.ticket(t, id), f.ticket(t, id)
		codes, reasons := race(func() (int, object) { return f.bind(one, f.login) }, func() (int, object) { return f.bind(two, login) })
		require.ElementsMatch(t, []int{200, 409}, codes)
		require.Contains(t, reasons, any("FEISHU_ALREADY_BOUND"))
		rows := f.links(t)
		require.Len(t, rows, 1)
		require.Len(t, f.events(t, feishu.ActionBind), round+1)
		refused := f.events(t, feishu.ActionBindRefused)
		require.Len(t, refused, round+1)
		// 后到的一方留拒绝记录。
		require.Equal(t, feishu.ReasonOccupied, *refused[round].ReasonCode)
		// 清掉后进行下一轮，证明结果不依赖先后。
		f.db.Client.UserCredential.DeleteOne(rows[0]).ExecX(viewer.NewSystemViewerContext(t.Context()))
	}
}

// TestFeishuBindTwoDevices 同一个人在两台设备同时首次绑定，都能进入，只有一条绑定和一条记录。
func TestFeishuBindTwoDevices(t *testing.T) {
	f := withFeishu(t, enterpriseFixture(t))
	id := openIDFor()
	one, two := f.ticket(t, id), f.ticket(t, id)
	codes, _ := race(func() (int, object) { return f.bind(one, f.login) }, func() (int, object) { return f.bind(two, f.login) })
	require.Equal(t, []int{200, 200}, codes)
	require.Len(t, f.links(t), 1)
	require.Len(t, f.events(t, feishu.ActionBind), 1)
}

// TestFeishuBindTwoFeishu 一个 HR 账号同时绑两个飞书编号，只有一个成功，账号代次行的锁使后到的一方看到前者。
func TestFeishuBindTwoFeishu(t *testing.T) {
	f := withFeishu(t, enterpriseFixture(t))
	for range 5 {
		one, two := f.ticket(t, openIDFor()), f.ticket(t, openIDFor())
		codes, reasons := race(func() (int, object) { return f.bind(one, f.login) }, func() (int, object) { return f.bind(two, f.login) })
		require.ElementsMatch(t, []int{200, 409}, codes)
		require.Contains(t, reasons, any("FEISHU_ACCOUNT_BOUND"))
		rows := f.links(t)
		require.Len(t, rows, 1)
		// 清掉后进行下一轮。
		f.db.Client.UserCredential.DeleteOne(rows[0]).ExecX(viewer.NewSystemViewerContext(t.Context()))
	}
	refused := f.events(t, feishu.ActionBindRefused)
	require.Len(t, refused, 5)
	require.Equal(t, feishu.ReasonLinked, *refused[0].ReasonCode)
}

// TestFeishuRebind 解绑后同一飞书编号能再绑原账号，也能绑别的账号；飞书会话立即失效，口令会话不受影响。
func TestFeishuRebind(t *testing.T) {
	f := withFeishu(t, enterpriseFixture(t))
	login, _ := f.member(t, "hr_a")
	before, id := f.rights(t), openIDFor()
	for range 2 {
		held := f.bound(t, id, f.login)
		code, out := activationRaw24(f.as(held), feishuUnbindPath, object{"password": f.login["password"]})
		require.Equal(t, 200, code, out)
		require.Equal(t, true, out["signedOut"])
		f.as(held).call(t, "me", nil, 401)
		f.call(t, "me", nil, 200)
	}
	require.NotNil(t, f.bound(t, id, login))
	require.Len(t, f.links(t), 1)
	// 两次解绑都留有记录，代次和权限没有推进。
	require.Len(t, f.events(t, feishu.ActionUnbindSelf), 2)
	require.Equal(t, before, f.rights(t))
}

// TestFeishuUnbindSelf 本人解绑要再输口令；口令不对不解绑也不退出登录，没有登录时拒绝。
func TestFeishuUnbindSelf(t *testing.T) {
	f := withFeishu(t, enterpriseFixture(t))
	f.as("").call(t, feishuUnbindPath, object{"password": f.login["password"]}, 401)
	require.Equal(t, "FEISHU_NOT_BOUND", f.call(t, feishuUnbindPath, object{"password": f.login["password"]}, 409)["reason"])
	f.bound(t, openIDFor(), f.login)
	require.Equal(t, "FEISHU_INVALID", f.call(t, feishuUnbindPath, object{}, 400)["reason"])
	wrong := f.call(t, feishuUnbindPath, object{"password": encoded24(t, f.fixture, "wrong-password")}, 403)
	require.Equal(t, "FEISHU_PASSWORD_WRONG", wrong["reason"])
	// 不能拿别人的口令解绑。
	login, _ := f.member(t, "hr_a")
	f.call(t, feishuUnbindPath, object{"password": login["password"]}, 403)
	require.Len(t, f.links(t), 1)
	f.call(t, "me", nil, 200)
	require.Equal(t, false, f.call(t, feishuUnbindPath, object{"password": f.login["password"]}, 200)["signedOut"])
	require.Empty(t, f.links(t))
}

// TestFeishuRecordRollback 业务记录写不进去时，绑定和解绑都整体撤销。
func TestFeishuRecordRollback(t *testing.T) {
	f := withFeishu(t, enterpriseFixture(t))
	fail := failEvents(f)
	ticket := f.ticket(t, openIDFor())
	code, out := f.bind(ticket, f.login)
	require.Equal(t, 503, code, out)
	require.Empty(t, f.links(t))
	require.Empty(t, f.events(t, feishu.ActionBind))
	// 故障没有消耗口令机会，恢复后用同一张凭据完成。
	*fail = false
	code, out = f.bind(ticket, f.login)
	require.Equal(t, 200, code, out)
	*fail = true
	f.call(t, feishuUnbindPath, object{"password": f.login["password"]}, 503)
	require.Len(t, f.links(t), 1)
	require.Empty(t, f.events(t, feishu.ActionUnbindSelf))
	f.as(out["tokens"].(object)["access_token"]).call(t, "me", nil, 200)
}

// failEvents 让事件写入失败，返回开关。此时命令已经写入，才能证明前面的写入也一起撤销。
func failEvents(f *feishuBook) *bool {
	fail := true
	f.db.Client.HcmEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if fail {
				return nil, errors.New("synthetic")
			}
			return next.Mutate(ctx, m)
		})
	})
	return &fail
}

// TestFeishuLoginRecords 企业不符和 HR 账号不能使用时留业务记录，企业编号只写摘要。
func TestFeishuLoginRecords(t *testing.T) {
	f := withFeishu(t, enterpriseFixture(t))
	login, uid := f.member(t, "hr_a")
	id := openIDFor()
	f.bound(t, id, login)
	f.db.Client.User.Update().Where(user.ID(uid)).SetStatus("DISABLED").ExecX(viewer.NewSystemViewerContext(t.Context()))
	code, out := f.open(t, id)
	require.Equal(t, 403, code)
	require.Equal(t, "FEISHU_ACCOUNT_UNAVAILABLE", out["reason"])
	// 同一编号换成其他飞书企业。
	_, begun := activationRaw24(f.as(""), "feishu/begin", object{"mode": "CLIENT"})
	stranger := f.remote.Issue(feishutest.Person{OpenID: id, TenantKey: "tenant-example-b", Name: "示例乙"})
	code, _ = activationRaw24(f.as(""), "feishu/login", object{"code": stranger, "state": begun["state"]})
	require.Equal(t, 403, code)
	events := f.events(t, feishu.ActionLoginRefuse)
	require.Len(t, events, 2)
	require.Equal(t, []string{feishu.ReasonAccount, feishu.ReasonTenant}, []string{*events[0].ReasonCode, *events[1].ReasonCode})
	// 记录里没有企业编号、飞书编号和姓名原文。
	text := string(events[0].Details) + string(events[1].Details) + events[0].ObjectKey + events[1].ObjectKey
	require.Contains(t, text, feishu.Digest("tenant-example-b"))
	for _, raw := range []string{"tenant-example-b", id, "示例乙"} {
		require.False(t, strings.Contains(text, raw))
	}
}
