// 实际占满的岗位在预检提醒，确认发单不抢编制和原号。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0059FormalShortage 先由启用占满唯一岗位，再验证正式导入仍只发给本人填写。
func TestPER0059FormalShortage(t *testing.T) {
	limit := int64(1)
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57, Limit: &limit})
	openFirst60(t, x)
	sheet := hireSheet58(publishIntake58(t, x, 1, 0), x)
	before := counts57(t, x)
	q, p := preview58(t, x, sheet)
	line := p["lines"].([]any)[0].(object)
	require.Equal(t, "ELIGIBLE", line["state"])
	require.Equal(t, true, line["shortage"])
	require.Equal(t, before, counts57(t, x))
	// 名额不足仍可开户到待填写，尚无送审资格和编号预占。
	sent := x.reader.call(t, intakePath57+"confirm", q, 200)
	require.Equal(t, "FILL", sent["lines"].([]any)[0].(object)["state"])
	again := x.reader.call(t, intakePath57+"confirm", q, 200)
	require.Equal(t, "ACCEPTED", again["lines"].([]any)[0].(object)["state"])
	require.Equal(t, intakeCases58(t, sent), intakeCases58(t, again))
	assertCounts58(t, x, before.users+1, before.access+1)
	require.Equal(t, 1, x.db.Client.HcmPerSeat.Query().CountX(x.ctx))
	require.Zero(t, x.db.Client.HcmPerNumberHold.Query().CountX(x.ctx))
}
