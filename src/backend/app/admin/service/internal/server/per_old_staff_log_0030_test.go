// 核对入口按已生成的固定动作留痕，原文与原号不可进入日志。
package server

import "testing"

// TestPER0030OldStaffLog 对照六个动作和未登记路径。
func TestPER0030OldStaffLog(t *testing.T) {
	checkActions18(t, "/admin/v1/enterprise-personnel/old-staff/", map[string]string{
		"prepare": "PrepareOldStaff", "upload": "UploadOldStaff", "tasks": "ListOldStaff",
		"view": "ViewOldStaff", "shown": "ShowOldStaff", "decide": "DecideOldStaff", "unknown": "PERSONNEL",
	})
}
