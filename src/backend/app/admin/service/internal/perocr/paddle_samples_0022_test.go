//go:build perocrsample && linux

// 仅在断网容器运行。测试目录必须按试验清单校验完 18 张合成图并只读挂载。
package perocr

import (
	"os"
	"testing"
)

// TestPER0022PaddleSamples 已核验的同一批图片，不将读到的姓名、日期或号码打印到日志。
func TestPER0022PaddleSamples(t *testing.T) {
	for _, mode := range []string{"clean", "skew", "glare", "corner", "blur", "low"} {
		t.Run(mode, func(t *testing.T) {
			sample22(t, mode, "front", "ID_NAME")
			sample22(t, mode, "front", "ID_TYPE")
			sample22(t, mode, "front", "ID_NUMBER")
			sample22(t, mode, "back", "ID_EXPIRY")
			sample22(t, mode, "bank", "CARD_NUMBER")
			sample22(t, mode, "bank", "CARD_HOLDER")
		})
	}
}

// sample22 原试验的虚构卡号不满足校验位，必须提醒人工核实。
func sample22(t *testing.T, mode, side, field string) {
	body, err := os.ReadFile("/samples/" + mode + "-" + side + ".png")
	if err != nil {
		t.Fatal("缺合成输入")
	}
	defer clear(body)
	got, err := Read(t.Context(), "/run/per-ocr", field, body)
	if err != nil {
		t.Error("进程未返回质量或读数", field)
		return
	}
	checkSample22(t, mode, field, got)
}

// checkSample22 不打印实际内容，合成读数仅在测试内直接核对。
func checkSample22(t *testing.T, mode, field string, got Result) {
	if mode == "clean" || mode == "skew" {
		expected := map[string]string{"CARD_HOLDER": "CHECK_PRINT", "ID_TYPE": "ID", "ID_NAME": "林样甲", "ID_NUMBER": "00000020991332000X", "ID_EXPIRY": "2099-12-31"}
		if want, ok := expected[field]; ok {
			if got.Obscured || got.Text != want {
				t.Error("清晰样本与底稿不符", field)
			}
			return
		}
	}
	// 缺损、反光、模糊、低清晰度和校验位错误的卡号不能补猜。
	if !got.Obscured || got.Text != "" {
		t.Error("需人工核对却返回识别值", field)
	}
}
