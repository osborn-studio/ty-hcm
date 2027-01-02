// 浏览器验收专用的登录时钟。只在临时编译映射里并入登录模块，仓库服务没有这个入口。
package identity

import (
	"sync/atomic"
	"time"
)

// FollowClock 开始服务前装入可推进的时刻。偏移为零时和服务器时间一致。
func (m *Manager) FollowClock(offset *atomic.Int64) {
	m.now = func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }
}
