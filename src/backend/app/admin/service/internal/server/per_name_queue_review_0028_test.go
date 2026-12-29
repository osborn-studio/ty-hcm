// 名单真实适配器与同名列表合流时，验证不同名单原案只需一次批量核权。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
)

// TestPER0028QueueReviewBatch 两份不同名单同名，列表与按单查询应使用同等次数的存储读取。
func TestPER0028QueueReviewBatch(t *testing.T) {
	c := newSameNameCase60(t)
	x := c.x
	// 上级已占用 0008，两份同名名单分别使用独立的原工号 0007 和 0006。
	submitOpeningName60(t, x, openingNameRow60("同名待核员工", "0006", "000098"))
	checkListQueries28(t, x, c.candidate.PersonID)
	// 未完成任务仅撤核对资格，选账资格仍有效。
	grant := x.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.UserID(int64(x.account.(float64))), hcmdirectgrant.ItemID("per.checkName")).OnlyX(x.ctx)
	rev := directRequest(t, x.fixture, grant.UserID, "REVOKE")
	rev["recordId"], rev["recordVersion"] = grant.ID, grant.Version
	directCommit(t, x.fixture, rev)
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Empty(t, page.Items)
}
