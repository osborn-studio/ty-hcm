// 供 AI 工具只读的组织和岗位摘要。范围判断全部沿用网页的函数，这里只挑字段、排先后。
package directory

import (
	"cmp"
	"context"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	wire "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

// OrgBrief 一个可见组织的摘要，不含负责人、编码、品牌和生效时段。
type OrgBrief struct {
	ID       uint32 // 稳定编号
	ParentID uint32 // 上级编号，没有上级或上级不可见时为零
	Name     string // 今天的名称
	Kind     string // 组织版本里的种类，还没登记版本时为空
	Type     string // 原目录里的类型，只在没有登记版本时使用
	Enabled  bool   // 是否启用
}

// PositionBrief 一个可见岗位的摘要，不含编制、说明和汇报关系。
type PositionBrief struct {
	Name    string // 岗位名称
	Code    string // 岗位编号，不是员工编号
	Org     string // 所属组织名称
	Enabled bool   // 是否启用
}

// orgBriefs 一次读出的可见组织。
type orgBriefs struct {
	rows    []OrgBrief // 可见组织
	limited bool       // 只能看到一部分组织
}

// VisibleOrgs 在只读快照里取本人今天看得到的组织，上级排在下级前面。不同步组织版本，因此不会写库。
func VisibleOrgs(ctx context.Context, db *ent.Client, a identity.Actor) ([]OrgBrief, error) {
	out, err := readOrgBriefs(ctx, db, a)
	if err != nil {
		return nil, err
	}
	sortOrgBriefs(out.rows)
	return out.rows, nil
}

// readOrgBriefs 和网页一样：登记过组织版本的用可见树，还没登记的用原目录。
func readOrgBriefs(ctx context.Context, db *ent.Client, a identity.Actor) (orgBriefs, error) {
	if !treeSelected(a) {
		return orgBriefs{}, ErrForbidden
	}
	tree, err := visibleAt(ctx, db, a, "")
	if err != nil {
		return orgBriefs{}, err
	}
	if tree.Managed {
		return orgBriefs{rows: snapshotBriefs(tree.Items), limited: tree.Limited}, nil
	}
	// 没有登记版本的企业，网页用的也是这一份。
	list, err := readResource(ctx, db, a, resourceRequest{"org", &wire.DirectoryQuery{All: true}})
	if err != nil {
		return orgBriefs{}, err
	}
	return orgBriefs{rows: directoryBriefs(list.Items), limited: tree.Limited}, nil
}

// snapshotBriefs 取组织版本里的种类。看不到的上级在读取时已经隐去。
func snapshotBriefs(items []*api.OrgSnapshot) []OrgBrief {
	rows := make([]OrgBrief, 0, len(items))
	for _, item := range items {
		n := item.GetNode()
		rows = append(rows, OrgBrief{ID: n.GetId(), ParentID: n.GetParentId(), Name: n.GetName(), Kind: item.Kind, Enabled: n.GetStatus() == "ON"})
	}
	return rows
}

// directoryBriefs 取原目录里的类型，两套编码含义不同，不能放在同一项里。
func directoryBriefs(items []*wire.DirectoryItem) []OrgBrief {
	rows := make([]OrgBrief, 0, len(items))
	for _, n := range items {
		rows = append(rows, OrgBrief{ID: n.Id, ParentID: n.ParentId, Name: n.Name, Type: n.Type, Enabled: n.Status == "ON"})
	}
	return rows
}

// sortOrgBriefs 按可见层级从上到下排，同一层按编号，翻页时先后固定。
func sortOrgBriefs(rows []OrgBrief) {
	parents := make(map[uint32]uint32, len(rows))
	for _, row := range rows {
		parents[row.ID] = row.ParentID
	}
	depth := make(map[uint32]int, len(rows))
	// 层数不会超过组织总数，资料有误成环时也能停下。
	for _, row := range rows {
		for id := row.ParentID; id != 0 && depth[row.ID] < len(rows); id = parents[id] {
			depth[row.ID]++
		}
	}
	slices.SortFunc(rows, func(a, b OrgBrief) int {
		return cmp.Or(cmp.Compare(depth[a.ID], depth[b.ID]), cmp.Compare(a.ID, b.ID))
	})
}

// VisiblePositions 先按岗位查看权限取网页同一份岗位，只能看部分组织的人再去掉看不到的组织。
func VisiblePositions(ctx context.Context, db *ent.Client, a identity.Actor) ([]PositionBrief, error) {
	list, err := readResource(ctx, db, a, resourceRequest{"position", &wire.DirectoryQuery{All: true}})
	if err != nil {
		return nil, err
	}
	orgs, err := readOrgBriefs(ctx, db, a)
	if err != nil {
		return nil, err
	}
	visible := make(map[uint32]bool, len(orgs.rows))
	for _, org := range orgs.rows {
		visible[org.ID] = true
	}
	// 沿用网页的先后：排序值、编号。
	rows := make([]PositionBrief, 0, len(list.Items))
	for _, item := range list.Items {
		if !orgs.limited || visible[item.OrgUnitId] {
			rows = append(rows, PositionBrief{Name: item.Name, Code: item.Code, Org: item.OrgUnitName, Enabled: item.Status == "ON"})
		}
	}
	return rows, nil
}
