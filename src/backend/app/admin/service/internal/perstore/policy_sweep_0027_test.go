// 暂存清理作业的登记内容只有一个开关，缺开关或夹带别的字段都不收。
package perstore

import (
	"strings"
	"testing"
)

// TestSweepSpec0027 登记和停用都要写明开关，范围只能是一个账套。
func TestSweepSpec0027(t *testing.T) {
	const on = `{"schemaVersion":1,"subtype":"SWEEP","companyKey":"co1","bookScope":[1],"orgScope":[4001],"zone":"Asia/Shanghai","business":"PER","basis":"B","enabled":true}`
	// 登记和停用用同一种内容，只差开关的值。
	for _, body := range []string{on, strings.Replace(on, "true", "false", 1)} {
		got, err := parsePolicy("APPROVAL", []byte(body))
		if err != nil || got.Subtype != "SWEEP" {
			t.Fatalf("合格的登记内容被拒绝：%v", err)
		}
	}
	// 不写开关不能当成停用，也不能带上清理时刻、保存天数这类内容。
	bad := map[string]string{`,"enabled":true`: ``, `true`: `"true"`, `[1]`: `[1,2]`, `[4001]`: `[]`, `"co1"`: `""`, `"enabled":true`: `"enabled":true,"days":1`}
	for from, to := range bad {
		if _, err := parsePolicy("APPROVAL", []byte(strings.Replace(on, from, to, 1))); err == nil {
			t.Fatalf("不合格的登记内容被接受，改动处 %s", from)
		}
	}
}
