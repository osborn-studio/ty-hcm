package data

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/testresult"
)

// DeviceApplyDecision 设备回填对既有结果行的写入决策(设计 §2.2 展示值规则 + C-4/C-5)。
type DeviceApplyDecision struct {
	WriteDisplay    bool // 是否写展示值 value_*(source→DEVICE)
	WriteDeviceCols bool // 是否写设备侧留痕三列 device_*
	ClearMissing    bool // 是否清缺测标记(设备有数据即非缺测)
}

// DecideDeviceApply 设备回填写入决策(纯函数,单测覆盖):
// 1) COMPUTED 行(PTA)恒拒写——仅系统计算可触碰;
// 2) G-8 幂等:measuredAt 不晚于行内 device_measured_at 时整体跳过(重复文件/旧快照);
// 3) 缺测行按"无人工值"处理:全量覆盖并清缺测(设计 §2.2);
// 4) MANUAL 行人工优先:仅更新 device_* 留痕列,展示值不动(C-5);
// 5) 其余(DEVICE/新值更新)全量覆盖。
// existing==nil 表示无既有行(调用方走 Create 路径),返回全写决策。
func DecideDeviceApply(existing *ent.TestResult, measuredAt time.Time) DeviceApplyDecision {
	// 无既有行:创建路径全写
	if existing == nil {
		return DeviceApplyDecision{WriteDisplay: true, WriteDeviceCols: true}
	}
	// PTA 等系统计算行:设备恒拒写
	if existing.Source == testresult.SourceComputed {
		return DeviceApplyDecision{}
	}
	// G-8 幂等:非更新的测量时间整体跳过
	if existing.DeviceMeasuredAt != nil && !measuredAt.After(*existing.DeviceMeasuredAt) {
		return DeviceApplyDecision{}
	}
	// 缺测行:设备有数据即非缺测,全量覆盖并清标记
	if existing.IsMissing {
		return DeviceApplyDecision{WriteDisplay: true, WriteDeviceCols: true, ClearMissing: true}
	}
	// 人工值优先:仅留痕设备侧
	if existing.Source == testresult.SourceManual {
		return DeviceApplyDecision{WriteDeviceCols: true}
	}
	// 设备值按最新覆盖
	return DeviceApplyDecision{WriteDisplay: true, WriteDeviceCols: true}
}
