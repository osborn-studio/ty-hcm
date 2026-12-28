// 同一核对人同一任务可有多个独立授权来源；只撤最早一份不能遮挡其余资格。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/directory"
	"google.golang.org/protobuf/encoding/protojson"
)

// TestPER0028QueueSources 同任务只能出现一次，原件和结论须沿用仍独立有效的一份资格。
func TestPER0028QueueSources(t *testing.T) {
	var role uint32
	x := startNameGrants28(t, nameCatalog28, func(a *approvalEnv) { role = secondNameGrant28(t, a) })
	x.store.Reviewers = directory.DispatchNameReviewers
	nameHTTP28(x)
	x.employ0037(t, formalApplicant0037{Name: "核对双来源"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "核对双来源"})
	d := x.register0037(t)
	x.fill0037(t, d)
	r := pendingNameReview28(t, x, d)
	// 只撤最先写入的池行所对应的真实授权。
	require.Equal(t, r.ID, openSingleNameTask28(t, x).ReviewId)
	revokeFirstNameSource28(t, x, r.ID, role)
	task := openSingleNameTask28(t, x)
	require.Equal(t, r.ID, task.ReviewId)
	decideName28(t, x.checker, task)
}

// revokeFirstNameSource28 从实际指派反查直授编号，不假设授权摘要排序。
func revokeFirstNameSource28(t *testing.T, x *formal0037, review int64, role uint32) {
	t.Helper()
	pools := x.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ReviewID(review)).Order(hcmpertaskpool.ByID()).AllX(x.ctx)
	require.Len(t, pools, 2)
	var id int64
	_, err := fmt.Sscanf(pools[0].SourceKey, "direct:%d:grant:", &id)
	require.NoError(t, err)
	// 角色来源不带直授号，按实际角色分配撤销。
	if id == 0 {
		c := allocationCase{fixture: x.fixture, roleID: role}
		c.save(t, uint32(x.account.(float64)))
		return
	}
	grant := x.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.ID(id)).OnlyX(x.ctx)
	rev := directRequest(t, x.fixture, grant.UserID, "REVOKE")
	rev["recordId"], rev["recordVersion"] = grant.ID, grant.Version
	directCommit(t, x.fixture, rev)
}

// secondNameGrant28 另行开通一份经模板审批的角色授权，不重复创建同一直授。
func secondNameGrant28(t *testing.T, x *approvalEnv) uint32 {
	t.Helper()
	f := x.fixture
	role := bookRoleAction(t, f, object{"action": "CREATE", "name": "第二核对岗", "code": "per-review", "description": "独立核对门店同名"})
	id := uint32(role["id"].(float64))
	rule := templateRule()
	rule["itemId"] = "per.checkName"
	f.approveTemplate(t, templateRequest(f.roleView(t, id), "EDIT", []object{rule}))
	bookRoleAction(t, f, object{"action": "ENABLE", "id": id, "expectedVersion": "2"})
	nameAssignment28(t, x, id)
	return id
}

// nameAssignment28 用独立批准件核准同一核对人承担第二份来源。
func nameAssignment28(t *testing.T, x *approvalEnv, role uint32) {
	t.Helper()
	c := allocationCase{fixture: x.fixture, roleID: role}
	in := c.input(t, uint32(x.account.(float64)), choice("per.checkName", "a"))
	in["until"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	raw, err := json.Marshal(in)
	require.NoError(t, err)
	q := &api.AllocationInput{}
	require.NoError(t, protojson.Unmarshal(raw, q))
	a := grantApproval(t, x.fixture, "m2", q)
	a["kind"] = "ASSIGNMENT"
	grantDocument(t, a)
	c.call(t, allocationChange, c.review(t, in), 200)
}
