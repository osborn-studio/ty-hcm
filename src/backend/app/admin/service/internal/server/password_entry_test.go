// 改密码和重置不影响入职单、不让离职的人回来，也会让 AI 工具的令牌失效。
package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"strings"
	"testing"

	// 框架日志也要一起检查。
	klog "github.com/go-kratos/kratos/v2/log"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
)

// TestPasswordEntryKept 待入职的人改密码或被重置后，重新登录仍能打开自己的入职单。
func TestPasswordEntryKept(t *testing.T) {
	x := startFormal0037(t)
	joiner := pendingActivation24(t, x, "joiner_f").user
	f := &passwordBook{feishuBook: withFeishu(t, x.fixture), user: joiner}
	// 还没有激活的账号走首次激活，不能重置。
	code, _ := activationRaw24(f.fixture, passwordIssuePath, object{"userId": joiner})
	require.Contains(t, []int{404, 409}, code)
	f.login = activateJoiner(t, f.feishuBook, joiner)
	entry, held, next := entryBody(t, f.feishuBook, joiner), f.enter(t, f.login), f.sealed(t)
	code, out := f.change(held, f.login["password"], next)
	require.Equal(t, 200, code, out)
	f.login = f.with(next)
	require.Equal(t, []int{401, 200}, []int{readEntry(f.feishuBook, held, entry), readEntry(f.feishuBook, f.enter(t, f.login), entry)})
	f.redeem(t, f.issue(t))
	require.Equal(t, 200, readEntry(f.feishuBook, f.enter(t, f.login), entry))
	// 仍是入职专用账号，没有因此得到别的页面。
	require.True(t, f.db.Client.HcmPerEntryAccess.Query().Where(e.UserID(int64(joiner)), e.StateNEQ("INVALID")).OnlyX(x.ctx).Dedicated)
}

// TestPasswordCancelledEntry 另一家公司的入职单已取消，本人改密码后满 30 天仍能收回入口。
func TestPasswordCancelledEntry(t *testing.T) {
	x := newExitCut52(t)
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: x.job.PersonID})
	d := x.register0037(t)
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	q := object{"caseId": fmt.Sprint(r.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version), "action": "CANCEL", "reason": "合成取消"}
	require.Equal(t, "CANCELLED", approvalConfirm(t, x.reader, q)["state"])
	row := x.db.Client.HcmPerEntryAccess.Query().Where(e.CaseID(d.CaseID)).OnlyX(x.ctx)
	f := &passwordBook{feishuBook: withFeishu(t, x.fixture), user: x.owner.User}
	f.login = object{"username": *x.db.Client.User.GetX(x.ctx, x.owner.User).Username}
	f.redeem(t, f.issue(t))
	next := f.sealed(t)
	code, out := f.change(f.enter(t, f.login), f.login["password"], next)
	require.Equal(t, 200, code, out)
	// 真库的触发器不许改到期任务，这里证明不改也认得原入口。
	n, err := data.RunDueEntryExpiry(x.ctx, x.db.Client, row.ExpiresAt.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, "INVALID", x.db.Client.HcmPerEntryAccess.GetX(x.ctx, row.ID).State)
}

// TestPasswordResetDeparted 已离职的人不能重置，离职前发的凭据也作废。
func TestPasswordResetDeparted(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	id, login := a.newExitReader(t)
	f := &passwordBook{feishuBook: withFeishu(t, a.fixture), user: uint32(id), login: login}
	f.stayAdmin(t)
	a.issue52(t)
	// 离职已批准、还没到最后一天，仍可以重置。
	ticket := f.issue(t)
	// 离职的人自己的账号，名下有一张早已办结的入职单，不能当作还有待办。
	owner := a.known0037(t, a.job.PersonID).owner.User
	a.cutByJob52(t)
	require.Equal(t, []any{403, "PASSWORD_RESET_INVALID"}, reasonOf(f.use(login["username"], ticket, f.sealed(t))))
	for _, user := range []any{id, owner} {
		require.Equal(t, []any{409, "PASSWORD_RESET_DEPARTED"}, reasonOf(activationRaw24(f.fixture, passwordIssuePath, object{"userId": user})))
	}
	require.Equal(t, []int{0, 1, 0}, f.counts(t))
}

// TestPasswordResetRehired 离职的人又有待填的入职单时可以重置，设好后能接着填。
func TestPasswordResetRehired(t *testing.T) {
	x := newExitCut52(t)
	x.issue52(t)
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: x.job.PersonID})
	d := x.register0037(t)
	_, self := x.selfOpen0035(t, d)
	x.cutByJob52(t)
	f := &passwordBook{feishuBook: withFeishu(t, x.fixture), user: x.owner.User}
	f.login = object{"username": *x.db.Client.User.GetX(x.ctx, x.owner.User).Username}
	f.stayAdmin(t)
	f.redeem(t, f.issue(t))
	// 走本人入口看自己的单据。
	self.token, _ = f.enter(t, f.login).(string)
	require.Contains(t, entryCases85(t, self), fmt.Sprint(d.CaseID))
}

// TestPasswordAgentTokens 改密码或发凭据后，AI 工具的令牌马上失效，设好新密码后也不恢复。
func TestPasswordAgentTokens(t *testing.T) {
	f := withAgent(t, templateFixture(t))
	id, login := bindEditor(t, f.fixture)
	p := &passwordBook{feishuBook: f.feishuBook, user: uint32(id.(float64)), login: login}
	held := p.enter(t, p.login)
	first := f.issue(t, held, "profile:self")
	require.Equal(t, 200, f.use(first, "me").code)
	next := p.sealed(t)
	code, out := p.change(held, p.login["password"], next)
	require.Equal(t, 200, code, out)
	refused(t, f.use(first, "me"), 401, "UNAUTHENTICATED")
	p.login = p.with(next)
	// 重新允许一台，再由管理员发凭据。
	second := f.issue(t, p.enter(t, p.login), "profile:self")
	ticket := p.issue(t)
	refused(t, f.use(second, "me"), 401, "UNAUTHENTICATED")
	p.redeem(t, ticket)
	for _, token := range []string{first, second} {
		refused(t, f.use(token, "me"), 401, "UNAUTHENTICATED")
	}
	require.Equal(t, []any{"INVALID", "INVALID"}, f.statuses(t, p.enter(t, p.login)))
}

// TestPasswordRecordRollback 业务记录写不进去时，密码、凭据和登录都不变。
func TestPasswordRecordRollback(t *testing.T) {
	f := withPassword(t)
	held, fail := f.enter(t, f.login), failEvents(f.feishuBook)
	failed := []any{503, "PLAT_UNAVAILABLE"}
	require.Equal(t, failed, reasonOf(f.change(held, f.login["password"], f.sealed(t))))
	require.Equal(t, failed, reasonOf(activationRaw24(f.fixture, passwordIssuePath, object{"userId": f.user})))
	f.as(held).call(t, "me", nil, 200)
	f.enter(t, f.login)
	*fail = false
	ticket, next := f.issue(t), f.sealed(t)
	*fail = true
	require.Equal(t, failed, reasonOf(f.use(f.login["username"], ticket, next)))
	f.as("").call(t, "login", f.with(next), 401)
	// 故障不算用过，恢复后同一张凭据还能用。
	*fail = false
	f.redeem(t, ticket)
	f.enter(t, f.login)
}

// captured 把两套日志都接到内存里，用例结束后还原。
func captured(t *testing.T) *bytes.Buffer {
	t.Helper()
	out, before, framework := &bytes.Buffer{}, log.Writer(), klog.GetLogger()
	log.SetOutput(out)
	klog.SetLogger(klog.NewStdLogger(out))
	t.Cleanup(func() {
		log.SetOutput(before)
		klog.SetLogger(framework)
	})
	return out
}

// TestPasswordLogs 成功、失败和中断时，日志和业务记录里都没有密码、凭据、摘要和登录名。
func TestPasswordLogs(t *testing.T) {
	f := withPassword(t)
	out, name, plain := captured(t), f.login["username"].(string), rand.Text()
	next, wrong, old := encoded24(t, f.fixture, plain), f.sealed(t), f.login["password"].(string)
	f.change(f.enter(t, f.login), wrong, next)
	f.change(f.enter(t, f.login), old, next)
	ticket := f.issue(t)
	f.use(name, rand.Text(), next)
	// 写业务记录时中断，此时请求里的密码和凭据都已经读出。
	repair := breakEvents(f)
	require.Equal(t, []any{503, "PLAT_UNAVAILABLE"}, reasonOf(f.use(name, ticket, next)))
	repair()
	require.Equal(t, 200, first(f.use(name, ticket, next)))
	text := out.String() + written(t, f)
	for _, want := range []string{"PASSWORD action=change result=OK", "PASSWORD action=issue result=OK", "PASSWORD action=use result=OK", "PASSWORD_PANIC action=use"} {
		require.Contains(t, text, want)
	}
	for _, secret := range []string{plain, next, wrong, old, ticket, strings.ToLower(ticket), name} {
		require.NotContains(t, text, secret)
	}
}

// breakEvents 让写业务记录时中断，返回恢复的方法。
func breakEvents(f *passwordBook) func() {
	broken := true
	f.db.Client.HcmEvent.Use(func(n ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if broken {
				panic("synthetic")
			}
			return n.Mutate(ctx, m)
		})
	})
	return func() { broken = false }
}

// written 三种业务记录的全部文字。
func written(t *testing.T, f *passwordBook) string {
	t.Helper()
	text := ""
	for _, action := range []string{passwordChanged, passwordIssued, passwordUsed} {
		for _, row := range f.events(t, action) {
			text += string(row.Details) + row.ObjectKey + row.ActorKey
		}
	}
	return text
}
