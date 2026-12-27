// 启动时只按部署配置选择本机识别程序，配置缺失或模型进程未就绪均停用识别。
package service

import (
	"os"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/perocr"
)

// 部署配置项由环境变量提供，目录须指向已隔离的私有本机套接字目录。
const (
	recognitionDirEnv       = "PLAT_PER_OCR_DIR"   // 本机 PaddleOCR 私有套接字目录
	recognitionSlotsEnv     = "PLAT_PER_OCR_SLOTS" // 同时识别数量上限，缺省为 1
	recognitionDefaultSlots = 1                    // 默认只允许一个未退出的识别
	recognitionMaxSlots     = 8                    // 单机识别并发硬上限
)

// InstalledRecognition 构造启动装配使用的本机识别配置，任何缺项都返回停用而不是启动失败。
func InstalledRecognition() LocalRecognition {
	slots := recognitionSlots()
	dir := strings.TrimSpace(os.Getenv(recognitionDirEnv))
	// 没有配置独立目录时不使用任何识别引擎，人工核验继续可用。
	if dir == "" {
		return LocalRecognition{Enabled: false, Version: "MANUAL", Slots: slots}
	}
	// 模型或进程核对在部署进程绑定套接字前完成，未就绪时按停用处理。
	if !perocr.Ready(dir) {
		cfg := PaddleOCR(dir, false)
		cfg.Slots = slots
		return cfg
	}
	cfg := PaddleOCR(dir, true)
	cfg.Slots = slots
	return cfg
}

// recognitionSlots 只接受有限正整数，无效值不改变默认单执行位。
func recognitionSlots() int {
	n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(recognitionSlotsEnv)))
	if err != nil || n < 1 {
		return recognitionDefaultSlots
	}
	// 超过硬上限按上限处理，避免占用过多本机识别进程。
	if n > recognitionMaxSlots {
		return recognitionMaxSlots
	}
	return n
}
