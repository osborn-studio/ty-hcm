// 岗位沿用 Holo 13292f8c 的职位表、所属组织和岗位编制数。
package directory

import (
	"context"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiporgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/membershipposition"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
)

// positionItem 转换 Holo 管理端可维护字段。
func positionItem(e *ent.Position) *api.DirectoryItem {
	return &api.DirectoryItem{
		Id: e.ID, OrgUnitId: orgValue(e.OrgUnitID), Name: orgValue(e.Name), Code: orgValue(e.Code),
		Status: string(orgValue(e.Status)), Type: string(e.Type), SortOrder: orgValue(e.SortOrder),
		Description: orgValue(e.Description), Headcount: orgValue(e.Headcount),
	}
}

// listPositions 以组织分支过滤岗位，保持与用户筛选一致。
func listPositions(ctx context.Context, db *ent.Client, tenant uint32, q *api.DirectoryQuery) (*api.DirectoryList, error) {
	return positionScope{tenant: tenant}.list(ctx, db, q)
}

// positionScope 一次岗位查询的范围。
type positionScope struct {
	tenant     uint32        // 当前企业
	view       directoryView // 账套和本人的组织范围
	candidates bool          // 只要今天有效的岗位，供用户分配时选择
}

// list 仅用户分配候选预先核验有效期，岗位维护仍可查看历史数据。
func (s positionScope) list(ctx context.Context, db *ent.Client, q *api.DirectoryQuery) (*api.DirectoryList, error) {
	tr, err := orgLoad(ctx, db, s.tenant)
	if err != nil {
		return nil, err
	}
	// 先定下能看的组织，再用一次查询取出岗位。
	orgs, err := s.orgs(tr, q.OrgUnitId)
	if err != nil {
		return nil, err
	}
	rows, err := s.query(db, orgs).Order(position.BySortOrder(), position.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	return tr.positionResults(rows, q)
}

// query 组织编号为空值表示全企业。一个组织都没有获准时是空列表，查询结果也为空。
func (s positionScope) query(db *ent.Client, orgs []uint32) *ent.PositionQuery {
	query := db.Position.Query().Where(position.TenantID(s.tenant), position.DeletedAtIsNil())
	if s.candidates {
		activePositionWindow(query, time.Now().UTC())
	}
	if orgs != nil {
		query.Where(position.OrgUnitIDIn(orgs...))
	}
	return query
}

// orgs 选中分支时只查本节点和下级。按本人裁剪时，看不到的分支按不存在处理。
func (s positionScope) orgs(tr *orgTree, root uint32) ([]uint32, error) {
	if root == 0 && s.view.own == nil {
		return nil, nil
	}
	nodes, err := tr.branch(root)
	if err != nil || s.view.own == nil {
		return orgIDs(nodes), err
	}
	// 分支根本身看不到时，不能靠筛选试出它是否存在。
	visible := s.view.sees(tr)
	if root != 0 && !visible[root] {
		return nil, ErrNotFound
	}
	return orgIDs(slices.DeleteFunc(nodes, func(n *orgNode) bool { return !visible[n.Id] })), nil
}

// positionResults 复用批量查询的组织名称，筛选后再统计和分页。
func (tr *orgTree) positionResults(rows []*ent.Position, q *api.DirectoryQuery) (*api.DirectoryList, error) {
	out := make([]*api.DirectoryItem, 0, len(rows))
	for _, row := range rows {
		item := positionItem(row)
		org := tr.nodes[item.OrgUnitId]
		if org == nil {
			return nil, ErrConflict
		}
		// 名称、编码、状态均匹配时才返回。
		if !orgMatches(item, q) {
			continue
		}
		item.OrgUnitName = org.Name
		out = append(out, item)
	}
	return pageRows(out, q), nil
}

// savePosition 新岗位由数据库分配编号，修改仅限本企业存在的岗位。
func savePosition(ctx context.Context, tx *ent.Tx, op *Operation) (uint32, error) {
	row, err := positionBefore(ctx, tx, op)
	if err != nil {
		return 0, err
	}
	previous := row.OrgUnitId
	if err = positionValidate(ctx, tx, op, row); err != nil {
		return 0, err
	}
	if op.ID == 0 {
		return positionCreate(ctx, tx, op, row)
	}
	// 停用或跨组织调整前检查引用。
	if row.Status == "OFF" || row.OrgUnitId != previous {
		if err = positionReference(ctx, tx, op); err != nil {
			return 0, err
		}
	}
	return op.ID, positionUpdate(ctx, tx, op, row)
}

// positionBefore 读取原岗位，错号、跨企业与已删除岗位均不允许修改。
func positionBefore(ctx context.Context, tx *ent.Tx, op *Operation) (*api.DirectoryItem, error) {
	if op.ID == 0 {
		return &api.DirectoryItem{}, nil
	}
	row, err := tx.Position.Query().Where(position.ID(op.ID), position.TenantID(op.TenantID), position.DeletedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return positionItem(row), nil
}

// positionValidate 校验所属组织、Holo 枚举和企业内唯一编码。
func positionValidate(ctx context.Context, tx *ent.Tx, op *Operation, r *api.DirectoryItem) error {
	// 新建和显式变更所属组织须能查看组织，独立编辑编制不触及该关系。
	if op.Has("orgUnitId") && !Allowed(op.Codes, "org", false) {
		return ErrForbidden
	}
	// 从持久化值合并，明确的零编制不会被忽略。
	if err := orgMergeFields("position", op, r); err != nil {
		return err
	}
	if r.OrgUnitId == 0 || position.TypeValidator(position.Type(r.Type)) != nil {
		return ErrInvalid
	}
	// 确认所属组织可用后才核验编码。
	if err := positionOrg(ctx, tx, op, r); err != nil {
		return err
	}
	return positionUnique(ctx, tx, op, r)
}

// positionOrg 核对新建或编辑岗位的组织归属。
func positionOrg(ctx context.Context, tx *ent.Tx, op *Operation, r *api.DirectoryItem) error {
	tr, err := orgLoad(ctx, tx.Client(), op.TenantID)
	if err != nil {
		return err
	}
	n := tr.nodes[r.OrgUnitId]
	if n == nil {
		return ErrNotFound
	}
	if n.Status != "ON" && (op.Has("orgUnitId") || r.Status == "ON") {
		return ErrInvalid
	}
	return nil
}

// positionUnique 使用同一租户约束查重，隔离其他客户的同名编码。
func positionUnique(ctx context.Context, tx *ent.Tx, op *Operation, r *api.DirectoryItem) error {
	exists, err := tx.Position.Query().Where(position.TenantID(op.TenantID),
		position.Code(r.Code), position.IDNEQ(op.ID)).Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return ErrConflict
	}
	return nil
}

// positionReference 在用成员及下级汇报关系均不得静默失效。
func positionReference(ctx context.Context, tx *ent.Tx, op *Operation) error {
	member, err := tx.MembershipPosition.Query().Where(membershipposition.TenantID(op.TenantID),
		membershipposition.PositionID(op.ID), membershipposition.DeletedAtIsNil(),
		membershipposition.StatusIn(membershipposition.StatusActive, membershipposition.StatusProbation, membershipposition.StatusLeave)).Exist(ctx)
	if err = orgInUse(member, err); err != nil {
		return err
	}
	// 核对 Holo 原有岗位汇报关系。
	sub, err := tx.Position.Query().Where(position.TenantID(op.TenantID), position.ReportsToPositionID(op.ID),
		position.DeletedAtIsNil(), position.StatusEQ(position.StatusOn)).Exist(ctx)
	if err = orgInUse(sub, err); err != nil {
		return err
	}
	return positionOtherRefs(ctx, tx, op)
}

// positionOtherRefs 兼容现有平台内嵌的单岗位及组织附带岗位。
func positionOtherRefs(ctx context.Context, tx *ent.Tx, op *Operation) error {
	linked, err := tx.MembershipOrgUnit.Query().Where(membershiporgunit.TenantID(op.TenantID), membershiporgunit.PositionID(op.ID),
		membershiporgunit.DeletedAtIsNil(), membershiporgunit.StatusEQ(membershiporgunit.StatusActive)).Exist(ctx)
	if err = orgInUse(linked, err); err != nil {
		return err
	}
	active, err := tx.Membership.Query().Where(membership.TenantID(op.TenantID), membership.PositionID(op.ID),
		membership.DeletedAtIsNil(), membership.StatusEQ(membership.StatusActive)).Exist(ctx)
	return orgInUse(active, err)
}

// positionCreate 写入通用岗位及授权企业，不接受外部指定编号。
func positionCreate(ctx context.Context, tx *ent.Tx, op *Operation, r *api.DirectoryItem) (uint32, error) {
	entity, err := tx.Position.Create().SetTenantID(op.TenantID).SetName(r.Name).SetCode(r.Code).
		SetOrgUnitID(r.OrgUnitId).SetType(position.Type(r.Type)).SetHeadcount(r.Headcount).
		SetDescription(r.Description).SetStatus(position.Status(r.Status)).SetSortOrder(r.SortOrder).
		SetCreatedAt(time.Now().UTC()).SetCreatedBy(op.ActorID).Save(ctx)
	if err != nil {
		return 0, err
	}
	return entity.ID, nil
}

// positionUpdate 在同一事务内更新已核验岗位。
func positionUpdate(ctx context.Context, tx *ent.Tx, op *Operation, r *api.DirectoryItem) error {
	return tx.Position.UpdateOneID(op.ID).Where(position.TenantID(op.TenantID), position.DeletedAtIsNil()).
		SetNillableName(orgPatch(op, "name", r.Name)).SetNillableCode(orgPatch(op, "code", r.Code)).
		SetNillableOrgUnitID(orgPatch(op, "orgUnitId", r.OrgUnitId)).
		SetNillableType(orgPatch(op, "type", position.Type(r.Type))).
		SetNillableHeadcount(orgPatch(op, "headcount", r.Headcount)).
		SetNillableDescription(orgPatch(op, "description", r.Description)).
		SetNillableStatus(orgPatch(op, "status", position.Status(r.Status))).
		SetNillableSortOrder(orgPatch(op, "sortOrder", r.SortOrder)).
		SetUpdatedAt(time.Now().UTC()).SetUpdatedBy(op.ActorID).Exec(ctx)
}
