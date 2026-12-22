// 在临时 PostgreSQL 中复验并发互撤与审计故障。仅为测试提供第二名管理员的已授权事实。
package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"net/http/httptest"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestLastAccountHTTP 单独管理人停用或变更身份时会失去有效范围。
func TestLastAccountHTTP(t *testing.T) {
	f := accountFixture(t)
	admin := f.call(t, "me", nil, 200)
	row := detail(t, f, admin)
	result := f.call(t, previewPath, actionInput(row, "DISABLE"), 409)
	if result["reason"] != "ACCOUNT_LAST_ADMIN" {
		t.Fatal("最后管理人未受保护")
	}
	catalog(t, f, "a")
	bind := actionInput(row, "BIND")
	bind["personKey"] = "m1"
	f.call(t, previewPath, bind, 409)
	if f.call(t, listPath+"?status=NORMAL", nil, 200)["total"] != "1" {
		t.Fatal("被拒绝的请求已生效")
	}
}

// assignAdmin 在相同账套复用上限与目录。只用于建立独立并发测试条件。
func assignAdmin(t *testing.T, f *fixture, row object) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	uid := uint32(row["id"].(float64))
	m := db.Membership.Query().Where(membership.UserID(uid)).OnlyX(ctx)
	a := db.HcmAssignment.Query().OnlyX(ctx)
	db.MembershipRole.Create().SetTenantID(uint32(a.TenantID)).SetMembershipID(m.ID).
		SetRoleID(uint32(a.RoleID)).SetStatus("ACTIVE").SetIsPrimary(true).ExecX(ctx)
	next := db.HcmAssignment.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetRoleID(a.RoleID).
		SetMembershipID(int64(m.ID)).SetAssignedBy(a.AssignedBy).SetValidFrom(a.ValidFrom).SetValidUntil(a.ValidUntil).
		SetReason("隔离模式并发复核").SaveX(ctx)
	loc, err := time.LoadLocation(db.HcmBook.GetX(ctx, a.BookID).TimeZone)
	ensure(t, err)
	start, end := scopetest.BusinessDays(a.ValidFrom, a.ValidUntil, loc)
	db.HcmMemberScope.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetRoleID(a.RoleID).
		SetAssignmentID(next.ID).SetGrantID(db.HcmGrant.Query().OnlyIDX(ctx)).SetScopeKind("BOOK").
		SetScopeKey(fmt.Sprint(a.BookID)).SetSourceVersion("1").SetValidFrom(a.ValidFrom).SetValidUntil(a.ValidUntil).
		SetDateFrom(start).SetDateTo(end).SetReason("同一账套").ExecX(ctx)
}

// TestAccountMutualDisableHTTP 两个管理员从同版快照分别停用对方。失败者不能再写同一企业。
func TestAccountMutualDisableHTTP(t *testing.T) {
	first := accountFixture(t)
	row, login := onboard(t, first)
	assignAdmin(t, first, row)
	second := *first
	second.token = second.call(t, "login", login, 200)["access_token"].(string)
	original := detail(t, first, first.call(t, "me", nil, 200))
	c1 := confirmInput(t, first, actionInput(row, "DISABLE"))
	c2 := confirmInput(t, &second, actionInput(original, "DISABLE"))
	compete(t, first, &second, []object{c1, c2})
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := first.db.Client
	if db.User.Query().Where(user.StatusEQ("NORMAL")).CountX(ctx) != 1 || db.HcmTenantGuard.Query().OnlyX(ctx).Version != 3 {
		t.Fatal("互撤后有效账号数或授权版本错误")
	}
	checkEvents(t, first, 2, login)
}

// compete 同时提交两次确认。先提交成功后，另一请求只能因失权或配置冲突被拒。
func compete(t *testing.T, f, g *fixture, commands []object) {
	start := make(chan struct{})
	result := make(chan int, 2)
	go postChange(f, commands[0], start, result)
	go postChange(g, commands[1], start, result)
	close(start)
	a, b := <-result, <-result
	if b == 200 {
		a, b = b, a
	}
	if a != 200 || (b != 401 && b != 403 && b != 409) {
		t.Fatalf("两个请求结果 %d %d", a, b)
	}
}

// postChange 仅回收 HTTP 状态码，工作协程不调用测试断言。
func postChange(f *fixture, input object, start <-chan struct{}, out chan<- int) {
	data, _ := json.Marshal(input)
	req := httptest.NewRequest("POST", "/admin/v1/"+changePath, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	r := httptest.NewRecorder()
	<-start
	f.http.ServeHTTP(r, req)
	out <- r.Code
}

// TestAccountAtomicHTTP 注入一次审计失败后，开户写入和授权控制版本均保持原状，同键可再试。
func TestAccountAtomicHTTP(t *testing.T) {
	f := accountFixture(t)
	in := newAccountInput(t, f)
	c := confirmInput(t, f, in)
	db := f.db.Client
	stop := true
	db.HcmEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if stop {
				return nil, errors.New("模拟审计故障")
			}
			return next.Mutate(ctx, m)
		})
	})
	f.call(t, changePath, c, 503)
	assertClean(t, f)
	stop = false
	f.call(t, changePath, c, 200)
	checkEvents(t, f, 1, in)
}

// assertClean 无孤立账号、凭据、成员、身份版本和受理记录。
func assertClean(t *testing.T, f *fixture) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	if db.User.Query().CountX(ctx) != 1 || db.UserCredential.Query().CountX(ctx) != 1 ||
		db.HcmAccountEpoch.Query().CountX(ctx) != 1 || db.Membership.Query().CountX(ctx) != 1 ||
		db.HcmTenantGuard.Query().OnlyX(ctx).Version != 1 || db.HcmCommand.Query().CountX(ctx) != 0 ||
		db.HcmEvent.Query().CountX(ctx) != 0 {
		t.Fatal("故障后仍有残留")
	}
}

// TestAccountRequestScope 不同目标允许相同请求号，同目标同动作异参仍拒绝。
func TestAccountRequestScope(t *testing.T) {
	f := accountFixture(t)
	a := newAccountInput(t, f)
	key := "request-same"
	first := f.call(t, changePath, confirmInput(t, f, a), 200)
	b := newAccountInput(t, f)
	b["username"] = "other-member"
	second := f.call(t, changePath, confirmInput(t, f, b), 200)
	one := actionInput(first, "DISABLE")
	one["requestKey"] = key
	two := actionInput(second, "DISABLE")
	two["requestKey"] = key
	c := confirmInput(t, f, one)
	f.call(t, changePath, c, 200)
	f.call(t, changePath, confirmInput(t, f, two), 200)
	f.call(t, changePath, c, 200)
	c["ticket"] = "changed"
	f.call(t, changePath, c, 409)
}

// TestPeopleFilterHTTP 同名人员可分开核对，授权范围外人员不影响计数。
func TestPeopleFilterHTTP(t *testing.T) {
	f := accountFixture(t)
	catalog(t, f, "f")
	out := f.call(t, peoplePath+"?page=2&pageSize=1", nil, 200)
	if out["total"] != "2" || out["items"].([]any)[0].(object)["personKey"] != "m2" {
		t.Fatal("核准目录分页错误")
	}
	if f.call(t, peoplePath+"?page=1&pageSize=20&query=other", nil, 200)["total"] != "0" {
		t.Fatal("范围外人员参与了计数")
	}
	f.call(t, peoplePath+"?page=1&pageSize=101", nil, 400)
}

// TestAccountFutureLossHTTP 接任人当前有效但会提前到期时，不能撤下原管理人。
func TestAccountFutureLossHTTP(t *testing.T) {
	f := accountFixture(t)
	row, _ := onboard(t, f)
	assignAdmin(t, f, row)
	own := detail(t, f, f.call(t, "me", nil, 200))
	in := actionInput(own, "DISABLE")
	c := confirmInput(t, f, in)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	id := db.Membership.Query().Where(membership.UserID(uint32(row["id"].(float64)))).OnlyIDX(ctx)
	db.HcmAssignment.Update().Where(hcmassignment.MembershipID(int64(id))).SetRevokedAt(time.Now().Add(time.Hour)).ExecX(ctx)
	result := f.call(t, changePath, c, 409)
	if result["reason"] != "ACCOUNT_LAST_ADMIN" {
		t.Fatal("接替时段已经缩短，仍未发现未来管理缺口")
	}
	f.call(t, previewPath, in, 409)
	if detail(t, f, own)["status"] != "NORMAL" {
		t.Fatal("被拒绝后状态已被改变")
	}
}

// TestAccountPrincipalHTTP 管理人撤权后连自己原先已成功的确认也不能回读。
func TestAccountPrincipalHTTP(t *testing.T) {
	f := accountFixture(t)
	in := newAccountInput(t, f)
	c := confirmInput(t, f, in)
	row := f.call(t, changePath, c, 200)
	old := confirmInput(t, f, actionInput(row, "DISABLE"))
	ctx := viewer.NewSystemViewerContext(t.Context())
	f.db.Client.HcmMemberScope.Update().SetRevokedAt(time.Now()).ExecX(ctx)
	f.call(t, changePath, c, 403)
	f.call(t, changePath, old, 403)
	f.call(t, listPath, nil, 403)
	f.call(t, peoplePath, nil, 403)
	checkEvents(t, f, 1, in)
}
