// 权限的最终结论在确认事务里形成。核对并发、重放、收权和原子回滚。
package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// allocationCounts 保存一次业务操作前后需要核对的持久化计数。
type allocationCounts struct {
	guard       int64 // 企业控制版本
	commands    int   // 受理命令数
	events      int   // 事件数
	assignments int   // 含历史的成员分配数
	scopes      int   // 含历史的成员范围数
	grants      int   // 授权修订数
	projections int   // 平台成员角色关联数
}

// counts 仅限独立测试数据库，按表统计直接核验审计和写入结果。
func (c *allocationCase) counts(t *testing.T) allocationCounts {
	t.Helper()
	db := c.db.Client
	ctx := viewer.NewSystemViewerContext(t.Context())
	return allocationCounts{
		guard:    db.HcmTenantGuard.Query().OnlyX(ctx).Version,
		commands: db.HcmCommand.Query().CountX(ctx), events: db.HcmEvent.Query().CountX(ctx),
		assignments: db.HcmAssignment.Query().CountX(ctx), scopes: db.HcmMemberScope.Query().CountX(ctx),
		grants: db.HcmGrant.Query().CountX(ctx), projections: db.MembershipRole.Query().CountX(ctx),
	}
}

// once 预览、确认重放、拒绝和失败不应产生额外授权版本及事件。
func (c *allocationCase) once(t *testing.T, before allocationCounts) {
	t.Helper()
	after := c.counts(t)
	if after.guard != before.guard+1 || after.commands != before.commands+1 || after.events != before.events+1 {
		t.Fatalf("一次受理应仅新增一份事件、命令及版本 %v -> %v", before, after)
	}
}

// TestAllocationReplayHTTP 已受理确认在服务重启后可回查。重用键改票或者当前失权均不得绕过检查。
func TestAllocationReplayHTTP(t *testing.T) {
	c := newAllocationCase(t)
	before := c.counts(t)
	cmd := c.review(t, c.input(t, 0, choice("view", "a")))
	saved := c.call(t, allocationChange, cmd, 200)
	c.restart()
	c.token = c.call(t, "login", c.login, 200)["access_token"].(string)
	again := c.call(t, allocationChange, cmd, 200)
	if !maps.Equal(saved, again) {
		t.Fatal("重启后受理结果发生变化")
	}
	// 原键不能替换为新的确认内容。
	changed := maps.Clone(cmd)
	changed["ticket"] = c.review(t, c.input(t, 0, choice("view", "b")))["ticket"]
	c.call(t, allocationChange, changed, 409)
	// 目录撤销后不能通过历史请求取得配置。
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", "")
	c.call(t, allocationChange, cmd, 403)
	c.once(t, before)
}

// TestAllocationNaturalPersonHTTP 关联账号即使登录名不同，也不得扩大同一自然人的权限。
func TestAllocationNaturalPersonHTTP(t *testing.T) {
	c := newAllocationCase(t)
	c.source["managers"].([]object)[0]["personKey"] = "m1"
	c.publish(t)
	a := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a"))
	before := c.counts(t)
	c.call(t, allocationPreview, c.input(t, a.id, choice("view", "a")), 403)
	a.expect(t, c.roleID)
	if before != c.counts(t) {
		t.Fatal("拒绝后仍有写入")
	}
}

// TestAllocationLostAuthorityHTTP 提交时依赖当前授予资格，预览令牌不具有独立授权能力。
func TestAllocationLostAuthorityHTTP(t *testing.T) {
	c := newAllocationCase(t)
	before := c.counts(t)
	cmd := c.review(t, c.input(t, 0, choice("view", "a")))
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", "")
	c.call(t, allocationChange, cmd, 403)
	if before != c.counts(t) {
		t.Fatal("失权后仍然受理")
	}
}

// TestAllocationAtomicHTTP 对成员分配注入审计失败，随后按原命令重新办理。
func TestAllocationAtomicHTTP(t *testing.T) {
	c := newAllocationCase(t)
	member := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a"))
	before := c.counts(t)
	cmd := c.review(t, c.input(t, member.id, choice("view", "a")))
	c.failFirstEvent()
	c.call(t, allocationChange, cmd, 503)
	if before != c.counts(t) {
		t.Fatal("回滚后存在残留分配、投影、事件或版本变化")
	}
	member.expect(t, c.roleID)
	// 已回滚的失败请求仍可使用同一预览重试。
	c.call(t, allocationChange, cmd, 200)
	member.expect(t, c.roleID, "view/a")
	c.once(t, before)
}

// failFirstEvent 只在本测试的独立 Ent 客户端模拟一次审计写入故障。
func (c *allocationCase) failFirstEvent() {
	var issued atomic.Bool
	c.db.Client.HcmEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			// 下一次重试恢复存储。
			if !issued.Swap(true) {
				return nil, errors.New("模拟成员授权审计存储故障")
			}
			return next.Mutate(ctx, m)
		})
	})
}

// TestAllocationRaceHTTP 同版的两个确认同时送达，只允许一个成为有效的成员授权。
func TestAllocationRaceHTTP(t *testing.T) {
	c := newAllocationCase(t)
	member := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a", "b"))
	before := c.counts(t)
	one := c.review(t, c.input(t, member.id, choice("view", "a")))
	two := c.review(t, c.input(t, member.id, choice("view", "b")))
	winner := c.concurrent(t, one, two)
	// 获胜选择要同时反映在管理端和持有旧登录会话的成员端。
	member.expect(t, c.roleID, "view/"+winner)
	assertSelection(t, c.call(t, c.path(member.id), nil, 200), "view", winner)
	c.once(t, before)
}

// concurrent 两次确认共用一个起跑信号，结果分别保留到独立通道以识别获胜方。
func (c *allocationCase) concurrent(t *testing.T, one, two object) string {
	t.Helper()
	start := make(chan struct{})
	first := c.pending(t, one, start)
	second := c.pending(t, two, start)
	close(start)
	a, b := <-first, <-second
	states := []int{a, b}
	slices.Sort(states)
	if !slices.Equal(states, []int{200, 409}) {
		t.Fatalf("两个同版请求结果为 %v", states)
	}
	if a == 200 {
		return "a"
	}
	return "b"
}

// pending 请求在主测试协程准备，工作协程只执行服务并发布状态码。
func (c *allocationCase) pending(t *testing.T, cmd object, start <-chan struct{}) <-chan int {
	t.Helper()
	body, err := json.Marshal(cmd)
	ensure(t, err)
	req := httptest.NewRequest("POST", "/admin/v1/"+allocationChange, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	out := make(chan int, 1)
	// 用同一个服务、同一操作员和不同请求号交叉验证锁后控制。
	go func() {
		result := httptest.NewRecorder()
		<-start
		c.http.ServeHTTP(result, req)
		out <- result.Code
	}()
	return out
}

// TestAllocationSamePersonRevokeHTTP 撤销可能影响显式拒绝，须由另一人办理。
func TestAllocationSamePersonRevokeHTTP(t *testing.T) {
	c := newAllocationCase(t)
	a := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a"))
	c.save(t, a.id, choice("view", "a"))
	in := c.input(t, a.id)
	cmd := c.review(t, in)
	before := c.counts(t)
	// 同一自然人的另一个账号办理由独立管理人发起的待确认申请，也必须重新核对。
	c.source["managers"].([]object)[0]["personKey"] = "m1"
	c.publish(t)
	c.call(t, allocationPreview, in, 403)
	c.call(t, allocationChange, cmd, 403)
	if before != c.counts(t) {
		t.Fatal("本人撤销导致授权记录发生变化")
	}
}
