// 原工作恢复只撤销系统重拍，不得吞掉其他独立退补。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0035ResumeManualReturns 保留人工退回及其基线，缺少证件照片继续允许补件。
func TestPER0035ResumeManualReturns(t *testing.T) {
	manual := FormReturn{Reason: 11, More: []int64{12}, Edition: 2}
	c := FormContent{Retake: true, Fields: map[string]FormValue{"phone": {Source: "SHARED", Edition: 3, Ref: 9}},
		Returns: map[string]FormReturn{"registration": manual, "bank.photo": manual, "identity.photo": {Edition: 1}}}
	changed := map[string]int64{}
	c.resumeShared(changed)
	// 联系方式只可逐版重认，原独立材料和卡照退补仍保留。
	require.True(t, c.SharedConfirmation("phone"))
	require.Equal(t, int64(9), changed["phone"])
	require.Equal(t, manual, c.Returns["registration"])
	require.Equal(t, manual, c.Returns["bank.photo"])
	require.True(t, c.requiresRecollection("identity.photo"))
	require.False(t, c.Retake)
}
