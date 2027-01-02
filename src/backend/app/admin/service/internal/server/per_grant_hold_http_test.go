// 待核授权的真实接口：第二位管理员查看、核准和放弃，其他身份一律拒绝。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

const holdRoot = accessRoot + "holds" // 待核清单的路径

// approval 是核准接口的请求正文，只带申请号、受让人和依据。
func (c *holdCase) approval(id int64) object {
	return object{"id": fmt.Sprint(id), "userId": c.user, "proof": "review-5", "independent": true}
}

// open 由第二位管理员读取未处理的申请。
func (c *holdCase) open(t *testing.T) []any {
	t.Helper()
	rows, _ := c.second.call(t, holdRoot, nil, 200)["items"].([]any)
	return rows
}

// TestPERGrantHoldHTTPApprove 核准后立即生效，重复提交返回同一编号，已核准的不能再放弃。
func TestPERGrantHoldHTTPApprove(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdRole(t, c.request(t, "a"))
	rows := c.open(t)
	require.Len(t, rows, 1)
	row := rows[0].(object)
	require.Equal(t, []any{fmt.Sprint(id), float64(c.user), float64(c.first(t).UserID)}, []any{row["id"], row["userId"], row["initiator"]})
	// 清单要带完整范围和日期，核准人才能核对。
	require.NotEmpty(t, row["scope"].(object)["choices"])
	before := c.grantRows(t)
	q := c.approval(id)
	got := c.second.call(t, holdRoot+"/approve", q, 200)
	require.NotContains(t, []any{nil, "", "0"}, got["grantId"])
	require.NotEqual(t, before, c.grantRows(t))
	after := c.grantRows(t)
	require.Equal(t, got, c.second.call(t, holdRoot+"/approve", q, 200))
	require.Equal(t, after, c.grantRows(t))
	require.Empty(t, c.open(t))
	c.second.call(t, holdRoot+"/drop", object{"id": fmt.Sprint(id)}, 409)
}

// TestPERGrantHoldHTTPRefuse 发起人、缺依据和多填依据都不能核准，申请保持待核。
func TestPERGrantHoldHTTPRefuse(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	before := c.grantRows(t)
	c.call(t, holdRoot+"/approve", c.approval(id), 403)
	none := c.approval(id)
	delete(none, "independent")
	c.second.call(t, holdRoot+"/approve", none, 400)
	// 两种依据只能选一项。
	both := c.approval(id)
	both["jobs"] = []string{"1"}
	c.second.call(t, holdRoot+"/approve", both, 400)
	c.second.call(t, holdRoot+"/approve", c.approval(id+1000), 404)
	require.Equal(t, before, c.grantRows(t))
	require.Len(t, c.open(t), 1)
}

// TestPERGrantHoldHTTPDrop 放弃不产生授权，之后不能再核准。
func TestPERGrantHoldHTTPDrop(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdRole(t, c.request(t, "a"))
	before := c.grantRows(t)
	c.second.call(t, holdRoot+"/drop", object{"id": fmt.Sprint(id)}, 200)
	require.Equal(t, before, c.grantRows(t))
	require.Empty(t, c.open(t))
	c.second.call(t, holdRoot+"/approve", c.approval(id), 409)
}

// TestPERGrantHoldHTTPStaff 普通员工和未登录的人看不到清单，也不能核准或放弃。
func TestPERGrantHoldHTTPStaff(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdRole(t, c.request(t, "a"))
	staff := c.worker(t)
	guest := *c.fixture
	guest.token = ""
	for _, v := range []struct {
		who  *fixture // 请求身份
		want int      // 预期状态码
	}{{staff, 403}, {&guest, 401}} {
		v.who.call(t, holdRoot, nil, v.want)
		v.who.call(t, holdRoot+"/approve", c.approval(id), v.want)
		v.who.call(t, holdRoot+"/drop", object{"id": fmt.Sprint(id)}, v.want)
	}
	require.Len(t, c.open(t), 1)
}
