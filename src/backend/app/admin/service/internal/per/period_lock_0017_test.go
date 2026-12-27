// 锁期词表同时约束发布与执行，未知旧锁不能掉出受阻查询。
package per

import (
	"slices"
	"testing"
)

// TestPER0017LockCodes 逐一核对冻结业务的锁集合，含第 5 批离职要复用的分类。
func TestPER0017LockCodes(t *testing.T) {
	valid := []string{"PER", "ENTRY", "EXIT", "TRANSFER", "MOVE"}
	for business, want := range map[string][]string{
		"ENTRY": {"PER", "ENTRY"}, "EXIT": {"PER", "EXIT"},
		"TRANSFER": {"PER", "MOVE", "TRANSFER"}, "MOVE": {"PER", "MOVE"},
		// 发布只取词表，未经分类的输入不能缩小锁期范围。
		"": valid, "PER": valid, "TERM": valid,
	} {
		known, unrelated := PeriodLockCodes(business)
		// 排除列表只允许出现合法且与该业务无关的码，历史未知码仍须查出。
		if len(known) != len(valid) || len(unrelated) != len(valid)-len(want) || slices.Contains(unrelated, "OFFBOARD") {
			t.Fatalf("%s 的词表 %v 或排除项 %v 有误", business, known, unrelated)
		}
		for _, code := range valid {
			blocked := !slices.Contains(unrelated, code)
			if !slices.Contains(known, code) || blocked != slices.Contains(want, code) {
				t.Errorf("%s 对 %s 锁的判定有误", business, code)
			}
		}
	}
}
