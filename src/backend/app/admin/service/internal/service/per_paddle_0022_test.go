// 配置只接受服务端本机目录。无人可用、进程退出或饱和时留给人工。
package service

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0022PaddleFallback 未部署、停用、非图片和执行位已满都不能让员工提交失败。
func TestPER0022PaddleFallback(t *testing.T) {
	for _, mode := range []string{"停用", "非图片", "饱和"} {
		r := &repo22{}
		s := NewRecognitionService(r, PaddleOCR(t.TempDir(), mode != "停用"))
		if mode == "饱和" {
			s.slot <- struct{}{}
		}
		h, err := s.Run(t.Context(), job22())
		if err != nil || h.Result != per.NoReading || r.writes != 1 || (r.reads == 1) != (mode == "非图片") {
			t.Fatal("未转人工或额外取图", mode)
		}
	}
}
