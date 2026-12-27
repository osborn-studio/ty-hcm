// 原件服务在外层已经登记时仍须维持该请求的安全日志边界。
package service

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/perlog"
)

// TestPER0021ViewTrace 同次下载依赖获得已有入口号，嵌套调用仍须核对动作白名单。
func TestPER0021ViewTrace(t *testing.T) {
	ctx, err := perlog.Begin(t.Context(), "DownloadPersonnelMaterial")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = perlog.Begin(ctx, "unknown-action"); err == nil {
		t.Fatal("嵌套动作绕过了白名单")
	}
	// 传送实际使用的上下文应与入口一致。
	s := ViewService{Store: &viewFake21{body: []byte("synthetic")}}
	var id string
	_, err = s.Download(ctx, request21(), func(c context.Context, b []byte) (int, error) {
		id = perlog.Trace(c)
		return len(b), nil
	})
	if err != nil || id != perlog.Trace(ctx) {
		t.Fatal("传送原件时丢失了下载入口的跟踪号")
	}
}
