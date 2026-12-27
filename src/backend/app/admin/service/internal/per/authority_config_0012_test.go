// 企业规则准备和核对使用各自的授予与自然人，任何旧动作名均不能绕行。
package per_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/policy"
)

// configGrant12 合成授予来自同一账套的企业配置目录，动作、节点和字段都要明确。
func configGrant12(action string) policy.Grant {
	g := accessGrant(action)
	switch action {
	case "config_load":
		g.State, g.Fields = []string{"STATELESS"}, map[string][]string{"config": {"write"}}
	case "config_confirm":
		g.State, g.Flow, g.Node = []string{"REQUESTED"}, "confirm", "config"
		g.Fields = map[string][]string{"config": {"read"}}
	}
	return g
}

// TestPER0012ConfigActions 分别核权，不能挪用另一动作、旧状态、错误用途或跨店拼接。
func TestPER0012ConfigActions(t *testing.T) {
	for _, action := range []string{"config_load", "config_confirm"} {
		q, g := accessRequest(action), configGrant12(action)
		if action == "config_confirm" {
			q.Maker = "other"
		}
		checkPERAccess(t, q, []policy.Grant{g}, true)
		wrong := g
		wrong.State = []string{"CONFIRMED"}
		checkPERAccess(t, q, []policy.Grant{wrong}, false)
		wrong = g
		wrong.Fields = map[string][]string{"config": {"masked"}}
		checkPERAccess(t, q, []policy.Grant{wrong}, false)
		// 同一动作整份授权须覆盖规则涉及的所有企业叶子，局部拒绝优先。
		q.Objects = []string{"org:11", "org:12"}
		l, r := g, g
		l.Objects, r.Objects = q.Objects[:1], q.Objects[1:]
		checkPERAccess(t, q, []policy.Grant{l, r}, false)
		checkPERAccess(t, q, []policy.Grant{g}, true)
		l.Deny = true
		checkPERAccess(t, q, []policy.Grant{g, l}, false)
	}
}

// TestPER0012ConfigIdentity 确认时按锁内核准的自然人回避，不能把另一登录的同人当成第二人。
func TestPER0012ConfigIdentity(t *testing.T) {
	q, g := accessRequest("config_confirm"), configGrant12("config_confirm")
	for _, maker := range []string{"", " ", q.Actor, " " + q.Actor, q.Actor + " "} {
		q.Maker = maker
		checkPERAccess(t, q, []policy.Grant{g}, false)
	}
	// 同一核对人可以复核另一位准备的规则，不能空节点放行。
	q.Maker = "other"
	checkPERAccess(t, q, []policy.Grant{configGrant12("config_load")}, false)
	checkPERAccess(t, q, []policy.Grant{g}, true)
	g.Node = ""
	checkPERAccess(t, q, []policy.Grant{g}, false)
	q.Actor = " hr"
	checkPERAccess(t, q, []policy.Grant{configGrant12("config_confirm")}, false)
}

// TestPER0012RetiredActions 历史代码不自动迁移、互授，也没有可用的兼容别名。
func TestPER0012RetiredActions(t *testing.T) {
	for _, action := range []string{"seat_confirm", "source_load", "source_confirm", "identity_confirm", "review_download"} {
		q, g := accessRequest(action), configGrant12("config_load")
		g.Action = action
		checkPERAccess(t, q, []policy.Grant{g}, false)
		q.Action = "config_load"
		checkPERAccess(t, q, []policy.Grant{g}, false)
	}
}
