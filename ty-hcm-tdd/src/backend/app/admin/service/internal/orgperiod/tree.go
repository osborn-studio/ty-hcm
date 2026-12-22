// 每个业务日从唯一根按父子关系校验全树，保持负责人和组织编号独立。
package orgperiod

// siblingKey 同一父节点下禁止同名，不同品牌的同名门店可共存。
type siblingKey struct {
	parent uint32 // 上级组织编号
	name   string // 节点名称
}

// verify 在同一天批量建立子节点索引并核对全树，不使用今日保存的路径。
func verify(view map[uint32]Node, root uint32) error {
	top, ok := view[root]
	// 核准根必须是启用中的集团或单体公司。
	if !ok || top.ParentID != 0 || top.Status != "ON" || top.Brand != "" || top.Kind != "GROUP" && top.Kind != "SINGLE" {
		return ErrConflict
	}
	codes := map[string]bool{}
	names := map[siblingKey]bool{}
	children := map[uint32][]Node{}
	// 按稳定编号和同级名称分别判重。
	for _, n := range view {
		key := siblingKey{n.ParentID, n.Name}
		// 停用记录仍持有原编码，合并目标需在同一视图中核对。
		if codes[n.Code] || names[key] || !validMerge(view, n) {
			return ErrConflict
		}
		codes[n.Code], names[key] = true, true
		// 其余节点只能从唯一根经父子关系到达。
		if n.ID != root {
			children[n.ParentID] = append(children[n.ParentID], n)
		}
	}
	return walk(top, children, len(view))
}

// validMerge 原组织必须停用，目标须为当日同一棵树上另一个启用节点。
func validMerge(view map[uint32]Node, n Node) bool {
	// 普通停用允许不指定合并去向。
	if n.MergeID == 0 {
		return true
	}
	return n.Status == "OFF" && n.MergeID != n.ID && view[n.MergeID].Status == "ON"
}

// branch 记录上级所在的经营范围，支持部门下设部门和档口。
type branch struct {
	node    Node   // 当前父组织
	brand   string // 最近经营公司的品牌
	inStore bool   // 是否在门店分支内
}

// walk 逐层遍历，唯一父节点下任何孤立或成环的分支都无法从根抵达。
func walk(top Node, children map[uint32][]Node, size int) error {
	queue := []branch{{node: top}}
	// 按父节点先行的顺序展开，一次只加入直接下级。
	for i := 0; i < len(queue); i++ {
		parent := queue[i]
		// 仅在合法分支中向下传递门店和品牌归属。
		for _, child := range children[parent.node.ID] {
			// 错误直属关系阻断整个当日视图。
			if !parent.allows(child) {
				return ErrConflict
			}
			next := branch{node: child, brand: parent.brand, inStore: parent.inStore || child.Kind == "STORE"}
			// 品牌节点为经营公司和门店指定同一品牌键。
			if child.Kind == "BRAND" {
				next.brand = child.Brand
			}
			queue = append(queue, next)
		}
	}
	// 未连通的组织不能作为独立根返回。
	if len(queue) != size {
		return ErrConflict
	}
	return nil
}

// allows 品牌公司直属集团，有品牌的经营公司和门店必须与直属上级同品牌。
func (p branch) allows(child Node) bool {
	// 停用组织不能继续承担启用中部门、门店等下级。
	if p.node.Status != "ON" && child.Status == "ON" {
		return false
	}
	kind := p.node.Kind
	// 根据业务分类核对直属上级，单体与直营模式允许省略品牌。
	switch child.Kind {
	case "BRAND":
		return kind == "GROUP"
	case "COMPANY":
		return (kind == "GROUP" || kind == "BRAND") && child.Brand == p.brand
	case "STORE":
		return company(kind) && child.Brand == p.brand
	// 档口是叶节点，必须在门店下。
	case "DEPARTMENT":
		return kind != "STALL" && (child.Brand == "" || child.Brand == p.brand)
	case "STALL":
		return p.inStore && (kind == "STORE" || kind == "DEPARTMENT") && (child.Brand == "" || child.Brand == p.brand)
	}
	return false
}

// company 门店的直属上级可为直营主体、品牌公司或同品牌经营公司。
func company(kind string) bool {
	return kind == "GROUP" || kind == "SINGLE" || kind == "BRAND" || kind == "COMPANY"
}
