// 单次预载本客户所有未删除节点，禁止在遍历组织时逐行查库。
package provision

import (
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
)

// siblings 使用父节点的实际标识，规范化后同一父级不能有重名组织。
type siblings struct {
	parent uint32 // 上级编号，零表示顶层
	name   string // 规范化名称
}

// validTree 核对本企业唯一根、同级重名、同企业编码、孤立节点和环。
func (s *opening) validTree(nodes []*ent.OrgUnit) bool {
	codes, names := map[string]bool{}, map[siblings]bool{}
	children := map[uint32][]*ent.OrgUnit{}
	for _, o := range nodes {
		if !s.validNode(o) {
			return false
		}
		parent := parentID(o)
		// 编号属于当前企业，名称仅在同级判重。
		code := strings.ToLower(strings.TrimSpace(*o.Code))
		label := siblings{parent, strings.ToLower(strings.TrimSpace(*o.Name))}
		if codes[code] || names[label] {
			return false
		}
		codes[code], names[label] = true, true
		children[parent] = append(children[parent], o)
	}
	return connected(children, len(nodes))
}

// parentID 空父表示根，显式的零编号已由 validNode 拒绝。
func parentID(o *ent.OrgUnit) uint32 {
	if o.ParentID == nil {
		return 0
	}
	return *o.ParentID
}

// validNode 原有根必须正处于可用时段。其他节点的启停日期不得倒置。
func (s *opening) validNode(o *ent.OrgUnit) bool {
	if o.Name == nil || strings.TrimSpace(*o.Name) == "" || o.Code == nil || strings.TrimSpace(*o.Code) == "" ||
		o.Status == nil || o.TenantID == nil || *o.TenantID != s.in.TenantID {
		return false
	}
	if o.StartAt != nil && o.EndAt != nil && !o.StartAt.Before(*o.EndAt) {
		return false
	}
	if o.ParentID != nil {
		return *o.ParentID != 0
	}
	return s.rootMatches(o) && (o.StartAt == nil || !o.StartAt.After(s.now)) && (o.EndAt == nil || o.EndAt.After(s.now))
}

// connected 每个节点只有一个父编号，从唯一根遍历不到的都是孤立、越界或构成闭环。
func connected(children map[uint32][]*ent.OrgUnit, total int) bool {
	if len(children[0]) != 1 {
		return false
	}
	queue := children[0]
	for i := 0; i < len(queue); i++ {
		parent := queue[i]
		// 启用的下级不可在停用上级下继续生效。
		for _, o := range children[parent.ID] {
			if *parent.Status == orgunit.StatusOff && *o.Status == orgunit.StatusOn {
				return false
			}
			queue = append(queue, o)
		}
	}
	return len(queue) == total
}
