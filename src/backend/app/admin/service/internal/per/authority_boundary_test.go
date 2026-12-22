// 人事审批不能将缺失节点作为通配符。
package per_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/policy"
)

// TestPERAccessExactNode 必须用同一份授权明确授予入职提交节点。
func TestPERAccessExactNode(t *testing.T) {
	grant := entryGrant()
	grant.Node = ""
	checkPERAccess(t, accessRequest("entry"), []policy.Grant{grant}, false)
}

// TestPERAccessEmptyActor 空白身份和对象不属于可信上下文。
func TestPERAccessEmptyActor(t *testing.T) {
	q := accessRequest("roster")
	q.Actor = "  "
	checkPERAccess(t, q, []policy.Grant{rosterGrant()}, false)
}

// TestPERAccessMissingNodeDeny 空节点不能放行，也不能令适用拒绝失效。
func TestPERAccessMissingNodeDeny(t *testing.T) {
	grant := entryGrant()
	grant.Node = ""
	checkPERAccess(t, accessRequest("entry"), []policy.Grant{grant, entryGrant()}, true)
	grant.Deny = true
	checkPERAccess(t, accessRequest("entry"), []policy.Grant{entryGrant(), grant}, false)
}
