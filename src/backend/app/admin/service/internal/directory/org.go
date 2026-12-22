// 组织读取沿用 Holo 13292f8c 的 OrgUnit 模型与 go-crud 树构造逻辑。
package directory

import (
	"context"
	"strings"
	"time"

	"github.com/tx7do/go-crud/pagination"
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// orgNode 仅用于本次请求，在分页前维护分支顺序。
type orgNode struct {
	*api.DirectoryItem            // 管理端可见的组织字段
	children           []*orgNode // 按排序值与稳定编号排列的子节点
}

// GetChildren 供 Holo 分页组件识别节点关系。
func (n *orgNode) GetChildren() []*orgNode { return n.children }

// orgTree 在当前租户内部维护根及稳定编号映射。
type orgTree struct {
	roots []*orgNode          // 顶层节点
	nodes map[uint32]*orgNode // 企业内稳定主键
}

// orgValue 将可空字段转换为协议默认值。
func orgValue[T any](v *T) T {
	if v != nil {
		return *v
	}
	var empty T
	return empty
}

// orgItem 沿用 Holo 的组织、负责人和法人展示字段。
func orgItem(e *ent.OrgUnit) *api.DirectoryItem {
	return &api.DirectoryItem{
		Id: e.ID, ParentId: orgValue(e.ParentID), Path: orgValue(e.Path),
		Name: orgValue(e.Name), Code: orgValue(e.Code), Type: string(orgValue(e.Type)),
		Status: string(orgValue(e.Status)), SortOrder: orgValue(e.SortOrder),
		Description: orgValue(e.Description), LeaderId: orgValue(e.LeaderID),
		IsLegalEntity: orgValue(e.IsLegalEntity), RegistrationNumber: orgValue(e.RegistrationNumber),
		TaxId: orgValue(e.TaxID), Address: orgValue(e.Address),
		Phone: orgValue(e.Phone), Email: orgValue(e.Email),
	}
}

// orgLoad 先按租户和软删除状态限定范围，再一次读取并验证树完整性。
func orgLoad(ctx context.Context, db *ent.Client, tenant uint32) (*orgTree, error) {
	rows, err := db.OrgUnit.Query().Where(orgunit.TenantID(tenant), orgunit.DeletedAtIsNil(), orgunit.Or(orgunit.StartAtIsNil(), orgunit.StartAtLTE(time.Now()))).
		Order(orgunit.BySortOrder(), orgunit.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	return orgBuild(rows)
}

// orgBuild 将同一企业已排序的组织组成索引树。
func orgBuild(rows []*ent.OrgUnit) (*orgTree, error) {
	tree := &orgTree{nodes: make(map[uint32]*orgNode, len(rows))}
	all := make([]*orgNode, 0, len(rows))
	// 采用稳定输入顺序的树构造，避免同序号节点翻页跳动。
	for _, row := range rows {
		n := &orgNode{DirectoryItem: orgItem(row)}
		all = append(all, n)
		tree.nodes[n.Id] = n
	}
	tree.roots = pagination.BuildTreeConstraint(all, func(p, c *orgNode) { p.children = append(p.children, c) })
	// 环或失联父节点不能静默丢弃。
	if len(orgPreorder(tree.roots)) != len(rows) {
		return nil, ErrConflict
	}
	return tree, nil
}

// orgPreorder 在内存中按先父后子的顺序遍历树，不按节点逐条查库。
func orgPreorder(nodes []*orgNode) []*orgNode {
	var rows []*orgNode
	var visit func([]*orgNode)
	visit = func(level []*orgNode) {
		for _, n := range level {
			rows = append(rows, n)
			visit(n.children)
		}
	}
	visit(nodes)
	return rows
}

// branch 只允许选择本企业的节点作为分支。
func (tr *orgTree) branch(root uint32) ([]*orgNode, error) {
	if root == 0 {
		return orgPreorder(tr.roots), nil
	}
	node := tr.nodes[root]
	if node == nil {
		return nil, ErrNotFound
	}
	return orgPreorder([]*orgNode{node}), nil
}

// orgBranchIDs 按成员选择的范围列出当前节点及全部下级。
func orgBranchIDs(ctx context.Context, db *ent.Client, tenant, rootID uint32) ([]uint32, error) {
	tr, err := orgLoad(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	nodes, err := tr.branch(rootID)
	if err != nil {
		return nil, err
	}
	return orgIDs(nodes), nil
}

// orgIDs 提取已核准的组织编号，供批量查询。
func orgIDs(nodes []*orgNode) []uint32 {
	ids := make([]uint32, len(nodes))
	for i, n := range nodes {
		ids[i] = n.Id
	}
	return ids
}

// orgMatches 组织及岗位支持按状态、名称或编码筛选。
func orgMatches(row *api.DirectoryItem, q *api.DirectoryQuery) bool {
	if q.Status != "" && row.Status != q.Status {
		return false
	}
	kw := strings.ToLower(strings.TrimSpace(q.Keyword))
	return strings.Contains(strings.ToLower(row.Name), kw) || strings.Contains(strings.ToLower(row.Code), kw)
}

// orgResults 父节点未命中时将本节点计入过滤结果的根数，不改原父编号。
func orgResults(nodes []*orgNode, q *api.DirectoryQuery) *api.DirectoryList {
	var roots uint64
	items := make([]*api.DirectoryItem, 0, len(nodes))
	hit := make(map[uint32]bool, len(nodes))
	// 分页以前得到完整的节点数和根数。
	for _, n := range nodes {
		if !orgMatches(n.DirectoryItem, q) {
			continue
		}
		if !hit[n.ParentId] {
			roots++
		}
		hit[n.Id] = true
		items = append(items, n.DirectoryItem)
	}
	out := pageRows(items, q)
	out.RootCount = roots
	return out
}

// orgLeaderNames 仅查询本企业在本页出现的负责人。
func orgLeaderNames(ctx context.Context, db *ent.Client, tenant uint32, items []*api.DirectoryItem) error {
	var ids []uint32
	for _, item := range items {
		if item.LeaderId != 0 {
			ids = append(ids, item.LeaderId)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	// 只加载用于展示的非敏感姓名字段。
	rows, err := db.User.Query().Where(user.TenantID(tenant), user.DeletedAtIsNil(), user.IDIn(ids...)).
		Select(user.FieldID, user.FieldRealname, user.FieldUsername).All(ctx)
	if err != nil {
		return err
	}
	orgFillLeaders(items, rows)
	return nil
}

// orgFillLeaders 优先展示姓名，账号尚未录入姓名时使用登录名。
func orgFillLeaders(items []*api.DirectoryItem, rows []*ent.User) {
	names := make(map[uint32]string, len(rows))
	for _, row := range rows {
		names[row.ID] = orgValue(row.Realname)
		if names[row.ID] == "" {
			names[row.ID] = orgValue(row.Username)
		}
	}
	for _, item := range items {
		item.LeaderName = names[item.LeaderId]
	}
}

// listOrgUnits 在租户内筛选有效可见目录；查询异常不降级为空或全量。
func listOrgUnits(ctx context.Context, db *ent.Client, tenant uint32, q *api.DirectoryQuery) (*api.DirectoryList, error) {
	tree, err := orgLoad(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	nodes, err := tree.branch(q.OrgUnitId)
	if err != nil {
		return nil, err
	}
	// 树按组织编号引用，客户端自行渲染层级。
	out := orgResults(nodes, q)
	if err = orgLeaderNames(ctx, db, tenant, out.Items); err != nil {
		return nil, err
	}
	return out, nil
}
