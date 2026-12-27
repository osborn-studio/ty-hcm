// 启动入口在未配置本机识别或资料仓储时停用后台任务，不阻塞服务启动。
package main

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/service"
)

// TestPER0022RecognitionStartDisabled 缺配置或资料仓储时后台识别不启动。
func TestPER0022RecognitionStartDisabled(t *testing.T) {
	t.Setenv("PLAT_BOOKS", "1")
	t.Setenv("PLAT_WORKSPACE", "1")
	t.Setenv("PLAT_DIRECTORY_ONLY", "")
	for _, platform := range []*service.Platform{nil, {}} {
		stop, started := startPersonnelRecognition(nil, platform)
		if started {
			t.Fatal("缺配置仍启动识别后台")
		}
		stop()
	}
}
