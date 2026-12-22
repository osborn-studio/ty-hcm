// 管理时段调用边界验收：无效输入直接返回空窗口，不访问数据库。
package adminscope_test

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/continuity"
)

// TestTimelineInvalidCall 空上下文、空客户端、零企业或零核验时刻均不得产生覆盖。
func TestTimelineInvalidCall(t *testing.T) {
	f := newTimeline(t)
	f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
	// 空上下文不得进入查询。
	got, err := adminscope.Timeline(nil, f.client, f.tenant, at) //nolint:staticcheck // 专门验证空上下文被拒绝，必须传 nil。
	expectTimelineEmpty(t, got, err)
	// 空客户端不得进入查询。
	got, err = adminscope.Timeline(context.Background(), nil, f.tenant, at)
	expectTimelineEmpty(t, got, err)
	// 零企业和零核验时刻同样直接返回空。
	got, err = adminscope.Timeline(f.system(), f.client, 0, at)
	expectTimelineEmpty(t, got, err)
	got, err = adminscope.Timeline(f.system(), f.client, f.tenant, time.Time{})
	expectTimelineEmpty(t, got, err)
}

// expectTimelineEmpty 核对无效调用没有错误或覆盖窗口。
func expectTimelineEmpty(t *testing.T, got []continuity.Window, err error) {
	t.Helper()
	expect(t, err, nil)
	if len(got) != 0 {
		t.Fatalf("无效调用仍产生覆盖 %+v", got)
	}
}
