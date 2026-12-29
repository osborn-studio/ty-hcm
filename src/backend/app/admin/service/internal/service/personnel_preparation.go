// 人事页面准备接口共用严格正文、当前选账身份和安全日志。
package service

import (
	"context"
	"sync"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// loginWindow 只按登录主体限制次数，不记录查询的账号。
type loginWindow struct {
	until time.Time // 本轮截止
	count int       // 本轮已查询次数
}

// loginChecks 同一服务实例内按经办账号共享限额。
var loginChecks = struct {
	sync.Mutex                        // 保护并发读写
	rows       map[uint32]loginWindow // 每个账号的当前窗口
}{rows: make(map[uint32]loginWindow)}

// allowLoginCheck 每分钟最多三十次，同时清理过期记录。
func allowLoginCheck(id uint32, now time.Time) bool {
	loginChecks.Lock()
	defer loginChecks.Unlock()
	// 过期窗口不再占用内存。
	for key, row := range loginChecks.rows {
		if !row.until.After(now) {
			delete(loginChecks.rows, key)
		}
	}
	row := loginChecks.rows[id]
	// 只在首笔开始计时。
	if row.count == 0 {
		row.until = now.Add(time.Minute)
	}
	if row.count >= 30 {
		return false
	}
	row.count++
	loginChecks.rows[id] = row
	return true
}

// CheckEntryLogin 通过选账会话限流，不能借此查询档案。
func (s *Platform) CheckEntryLogin(ctx context.Context, q *api.EntryLoginQuery) (*api.EntryLoginResult, error) {
	return rosterCall(ctx, s, q, func(a directory.SelfAccess) (*api.EntryLoginResult, error) {
		// 账号取自会话，不允许请求控制限额键。
		if !allowLoginCheck(a.User.UserID, time.Now()) {
			return nil, errPERBusy
		}
		return a.CheckEntryLogin(ctx, q)
	})
}

// ListEntryPosts 供入职和异动选择当前可用的岗位资料。
func (s *Platform) ListEntryPosts(ctx context.Context, q *api.EntryPostQuery) (*api.EntryPostPage, error) {
	return rosterCall(ctx, s, q, func(a directory.SelfAccess) (*api.EntryPostPage, error) {
		return a.EntryPosts(ctx, q)
	})
}

// ChangeEntryArrangement 只接受当前选账会话，不接受代传办理人。
func (s *Platform) ChangeEntryArrangement(ctx context.Context, q *api.EntryArrangementChange) (*api.EntryArrangementResult, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryArrangementResult, error) {
		return w.ChangeArrangement(ctx, q)
	})
}
