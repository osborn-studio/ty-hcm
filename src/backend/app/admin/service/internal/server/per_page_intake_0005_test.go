// 导入页直接提供安全问题定位及同一截止时刻。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

// TestPERPage0005Intake 同一初始截止不因再次预检而延长。
func TestPERPage0005Intake(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireFile57(t, x)
	sheet[0].Rows[1][8] = ""
	q := uploadIntake57(t, x, sheet)
	out := x.reader.call(t, intakePath57+"preview", q, 200)
	require.NotEmpty(t, out["deadline"])
	expiry, err := time.Parse(time.RFC3339, out["deadline"].(string))
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().UTC().Add(24*time.Hour), expiry, time.Minute)
	// 页面与下载都不显示工资或原文。
	issue := out["issues"].([]any)[0].(object)
	require.Equal(t, float64(2), issue["row"])
	require.Equal(t, float64(9), issue["column"])
	require.NotEmpty(t, issue["problem"])
	require.NotEmpty(t, issue["fix"])
	require.NotContains(t, issue, "value")
	require.Equal(t, out["deadline"], x.reader.call(t, intakePath57+"preview", q, 200)["deadline"])
}

// TestPERPage0005Template 已授权的模板、本人待续批次和每行登记号来源一致。
func TestPERPage0005Template(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireFile57(t, x)
	q := uploadIntake57(t, x, sheet)
	opts := x.reader.call(t, intakePath57+"template", object{"optionsOnly": true}, 200)
	require.NotEmpty(t, opts["options"])
	opt := opts["options"].([]any)[0].(object)
	require.Equal(t, "a", opt["objectId"])
	require.Equal(t, "rule-ENTRY", opt["templateKey"])
	require.Equal(t, "4001", opt["store"])
	require.Equal(t, q["requestId"], opts["batches"].([]any)[0].(object)["requestId"])
	// 只核实已获权的本批行，禁带工资原值。
	out := x.reader.call(t, intakePath57+"preview", q, 200)
	require.NotEmpty(t, out["firstAt"])
	line := out["lines"].([]any)[0].(object)
	require.Equal(t, sheet[0].Rows[1][0], line["registration"])
	require.Equal(t, "合成甲", line["name"])
	require.Equal(t, x.day, line["start"])
	require.NotEmpty(t, line["storeName"])
	require.NotEmpty(t, line["positionName"])
	require.NotContains(t, line, "amount")
}
