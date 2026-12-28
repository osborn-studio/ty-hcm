// 复用多人审批夹具，确认互换先后时严格按实际办理顺序保留一份批准。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0069Pool 不以并发时碰巧由某一账号先到代替两个方向。
func TestPER0069Pool(t *testing.T) {
	t.Run("AgentFirst", func(t *testing.T) { pool69(t, false) })
	t.Run("CheckerFirst", func(t *testing.T) { pool69(t, true) })
}

// pool69 先行者完成预查并排队写入后，后到者再从独立会话进入审批。
func pool69(t *testing.T, reverse bool) {
	pair, d, q := poolRaceSetup0015(t)
	path := approvalPath + "change"
	calls := [2]act69{post69(t, pair.reader, path, q[0]), post69(t, pair.checker, path, q[1])}
	order := order69{reverse: reverse, precheck: true}
	got := order.run(t, pair.fixture, calls)
	indices := order.indices()
	require.Equal(t, 200, got[indices[0]])
	require.Equal(t, 409, got[indices[1]])
	checkWinner0015(t, pair.db.Client, d)
}
