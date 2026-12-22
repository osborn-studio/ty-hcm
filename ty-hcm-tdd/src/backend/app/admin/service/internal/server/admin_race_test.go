// 两名实际登录的管理员对同一账套并发操作，以独立 PostgreSQL 模式核对最终状态。
package server_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
)

// adminPair 是共享同一管理账套的两名管理员及各自会话。
type adminPair struct {
	*allocationCase             // 初始管理人及隔离库
	initial         uint32      // 初始管理人账号
	colleague       storeMember // 新增管理人
}

// twoAdmins 仅通过真实接口建立一位覆盖现有管理时段的第二管理员。
func twoAdmins(t *testing.T) adminPair {
	t.Helper()
	c := newAllocationCase(t)
	id := uint32(c.call(t, "me", nil, 200)["id"].(float64))
	next := c.hire(t, "m1")
	in := manage(t, c.fixture, "ADD", next.id)
	// 两人的实际截止一致，任何一方都能独立承担原有覆盖。
	in["until"] = managerState(t, c.fixture, 0)["gapAt"]
	c.call(t, saveAdmin, managerTicket(t, c.fixture, in), 200)
	managerState(t, next.session, 0)
	return adminPair{allocationCase: c, initial: id, colleague: next}
}

// mutual 与对方在同一版本各取一张票据。
func (p adminPair) mutual(t *testing.T) (object, object) {
	t.Helper()
	a, b := p.fixture, p.colleague.session
	first := managerTicket(t, a, manage(t, a, "REMOVE", p.colleague.id))
	second := managerTicket(t, b, manage(t, b, "REMOVE", p.initial))
	return first, second
}

// adminPending 在主协程构造独立登录请求，工作协程只执行路由并汇报状态。
func adminPending(t *testing.T, f *fixture, cmd object, start <-chan struct{}) <-chan int {
	t.Helper()
	data, err := json.Marshal(cmd)
	ensure(t, err)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+saveAdmin, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	result := make(chan int, 1)
	// 两名管理员共用起跑信号，分别接收各自的真实响应。
	go func() {
		out := httptest.NewRecorder()
		<-start
		f.http.ServeHTTP(out, req)
		result <- out.Code
	}()
	return result
}

// TestAdminMutualRemoveHTTP 两名管理员同一版本并发互撤，只能留下一名有效管理员和一次真实变更。
func TestAdminMutualRemoveHTTP(t *testing.T) {
	p := twoAdmins(t)
	before := p.counts(t)
	a, b := p.mutual(t)
	start := make(chan struct{})
	first := adminPending(t, p.fixture, a, start)
	second := adminPending(t, p.colleague.session, b, start)
	close(start)
	// 确认响应归属和失权后的旧会话状态。
	p.checkWinner(t, <-first, <-second)
	p.once(t, before)
}

// checkWinner 后到的请求因操作者已失权或版本变化被拒，不能让两人同时失管。
func (p adminPair) checkWinner(t *testing.T, a, b int) {
	t.Helper()
	winner, loser := p.fixture, p.colleague.session
	if b == 200 {
		winner, loser = loser, winner
		a, b = b, a
	}
	if a != 200 || (b != 403 && b != 409) {
		t.Fatalf("并发互撤响应为 %d、%d", a, b)
	}
	managerState(t, winner, 0)
	loser.call(t, mgmt, nil, 403)
}

// TestAdminLostAuthorityHTTP 预览后先被对方撤销，持有原票和原会话也不能再办理。
func TestAdminLostAuthorityHTTP(t *testing.T) {
	p := twoAdmins(t)
	before := p.counts(t)
	first, second := p.mutual(t)
	// 先由新任管理人撤下初始管理人，再检验初始管理人的旧票据。
	p.colleague.session.call(t, saveAdmin, second, 200)
	p.call(t, saveAdmin, first, 403)
	p.call(t, mgmt, nil, 403)
	managerState(t, p.colleague.session, 0)
	p.once(t, before)
}

// TestAdminAuditRollbackHTTP 审计失败必须回滚新增权限、命令和版本，恢复后可用原票提交。
func TestAdminAuditRollbackHTTP(t *testing.T) {
	c := newAllocationCase(t)
	target := c.hire(t, "m1")
	before := c.counts(t)
	cmd := managerTicket(t, c.fixture, manage(t, c.fixture, "ADD", target.id))
	c.failFirstEvent()
	c.call(t, saveAdmin, cmd, 503)
	if c.counts(t) != before {
		t.Fatal("审计失败后仍有管理分配、范围、角色或受理记录")
	}
	target.session.call(t, mgmt, nil, 403)
	// 原票重试后再重放，始终只有一笔成功结果。
	saved := c.call(t, saveAdmin, cmd, 200)
	replay := c.call(t, saveAdmin, cmd, 200)
	if !maps.Equal(saved, replay) {
		t.Fatal("原票重放结果与首次受理不符")
	}
	managerState(t, target.session, 0)
	c.once(t, before)
}
