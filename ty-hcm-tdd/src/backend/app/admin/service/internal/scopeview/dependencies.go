// 统计变更可能涉及的固定审批版本及在途任务。
package scopeview

import (
	"encoding/json"
	"strconv"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/roles"
)

// dependencies 同角色的其他账套不参与本次影响统计。
func (b *batch) dependencies() error {
	rows, err := b.db.HcmTask.Query().Where(hcmtask.TenantID(b.TenantID), hcmtask.BookID(b.BookID),
		hcmtask.RoleIDIn(b.ids...), hcmtask.StateIn("OPEN", "BLOCKED")).Select(hcmtask.FieldRoleID).All(b.ctx)
	if err != nil {
		return err
	}
	// 一个任务只记入对应角色。
	for _, row := range rows {
		b.entries[*row.RoleID].view.Tasks++
	}
	return b.ruleCount()
}

// frozen 已退出当前配置的规则，仍可能被本账套未结修订引用。
func (r *reader) frozen(s *sql.Selector) {
	revisions := sql.Table(hcmrevision.Table)
	ids := sql.Select(revisions.C(hcmrevision.FieldFlowRuleID)).From(revisions).Where(sql.And(
		sql.EQ(revisions.C(hcmrevision.FieldTenantID), r.TenantID),
		sql.EQ(revisions.C(hcmrevision.FieldBookID), r.BookID),
		sql.In(revisions.C(hcmrevision.FieldApprovalState), "PENDING", "BLOCKED")))
	s.Where(sql.In(s.C(hcmflowrule.FieldID), ids))
}

// ruleCount 查询当前、预约或在途引用的固定规则，按版本去重。
func (b *batch) ruleCount() error {
	active := hcmflowrule.And(hcmflowrule.ValidUntilGT(b.At),
		hcmflowrule.Or(hcmflowrule.RevokedAtIsNil(), hcmflowrule.RevokedAtGT(b.At)))
	rows, err := b.db.HcmFlowRule.Query().Where(hcmflowrule.TenantID(b.TenantID), hcmflowrule.BookID(b.BookID),
		hcmflowrule.Or(active, b.frozen)).Select(hcmflowrule.FieldNodes).All(b.ctx)
	if err != nil {
		return err
	}
	// 同一修订的多个节点命中时只计一次。
	for _, rule := range rows {
		refs, err := references(rule.Nodes)
		if err != nil {
			return err
		}
		for id := range refs {
			if r := b.entries[id]; r != nil {
				r.view.Rules++
			}
		}
	}
	return nil
}

// references 同时接受数字和 ProtoJSON 的十进制字符串，不明节点必须停止统计。
func references(data []byte) (map[int64]bool, error) {
	var nodes []struct {
		RoleID *json.Number `json:"roleId"` // 主管或本人节点不指定角色
	}
	if err := json.Unmarshal(data, &nodes); err != nil || nodes == nil {
		return nil, roles.ErrConflict
	}
	refs := make(map[int64]bool)
	// 每个角色在一条规则中的重复节点不重复计数。
	for _, node := range nodes {
		if node.RoleID == nil {
			continue
		}
		id, err := strconv.ParseInt(node.RoleID.String(), 10, 64)
		if err != nil {
			return nil, roles.ErrConflict
		}
		refs[id] = true
	}
	return refs, nil
}
