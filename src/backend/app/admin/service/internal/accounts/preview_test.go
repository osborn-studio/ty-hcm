// 预览只绑定已核准的变更、来源、身份与受影响的管理时段。
package accounts

import (
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestFrozenPreview 票据不允许转让、换动作或跨用同一请求。
func TestFrozenPreview(t *testing.T) {
	s := New(nil, nil)
	a := roles.Actor{Epoch: 1, TenantID: 2, UserID: 3, BookID: 4}
	p := pending{Actor: a, Input: Change{ID: 9, Action: "DISABLE", RequestKey: rand.Text()}}
	c, err := s.remember(p)
	if err != nil || c.Ticket == "" {
		t.Fatal("未签发预览")
	}
	if _, ok := s.lookup(a, c); !ok {
		t.Fatal("本人预览不能读取")
	}
	a.Epoch++
	if _, ok := s.lookup(a, c); ok {
		t.Fatal("新身份继承旧预览")
	}
	a.Epoch--
	checkReplaced(t, s, a, c)
}

// checkReplaced 目标和请求键都不能替换。
func checkReplaced(t *testing.T, s *Store, a roles.Actor, c Confirm) {
	old := c
	c.ID++
	if _, ok := s.lookup(a, c); ok {
		t.Fatal("目标被换")
	}
	old.RequestKey = rand.Text()
	if _, ok := s.lookup(a, old); ok {
		t.Fatal("请求键被换")
	}
}

// TestFutureGap 拒绝以临时或其他账套接替完整时段。
func TestFutureGap(t *testing.T) {
	now := time.Now()
	w := continuity.Window{TenantID: 1, Scope: "2", UserID: 5}
	next := w
	next.UserID, next.End = 6, now.Add(time.Hour)
	windows := []continuity.Window{w, next}
	if coverage(windows, 1, 5, now) != ErrLastAdmin {
		t.Fatal("放过未来管理缺口")
	}
	windows[1].End = time.Time{}
	if coverage(windows, 1, 5, now) != nil {
		t.Fatal("正常连续覆盖受阻")
	}
	windows[1].Scope = "3"
	if coverage(windows, 1, 5, now) != ErrLastAdmin {
		t.Fatal("使用其他账套")
	}
	if coverage(windows, 1, 7, now) != nil {
		t.Fatal("误拦普通账号")
	}
}
