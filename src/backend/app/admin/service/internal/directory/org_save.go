// 组织维护衔接 Holo 的 Ent 创建、修改和路径算法，复用外层授权事务。
package directory

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	entCrud "github.com/tx7do/go-crud/entgo"
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
)

// saveOrgUnit 只更新已定位的实体，无效更新不转为新建。
func saveOrgUnit(ctx context.Context, tx *ent.Tx, op *Operation) (uint32, error) {
	tr, err := orgLoad(ctx, tx.Client(), op.TenantID)
	if err != nil {
		return 0, err
	}
	row, err := tr.prepare(op)
	if err != nil {
		return 0, err
	}
	if err = guardRoot(op, row, tr); err != nil {
		return 0, err
	}
	// 核对本次涉及的负责人和有效引用。
	if err = tr.linksAllowed(ctx, tx, op, row); err != nil {
		return 0, err
	}
	if op.ID == 0 {
		return tr.create(ctx, tx, op, row)
	}
	return op.ID, tr.update(ctx, tx, op, row)
}

// linksAllowed 先验证负责人，再验证受影响的关联。
func (tr *orgTree) linksAllowed(ctx context.Context, tx *ent.Tx, op *Operation, row *api.DirectoryItem) error {
	if err := orgLeader(ctx, tx, op, row); err != nil {
		return err
	}
	return orgDisableCheck(ctx, tx, op, tr)
}

// orgCreate 写入 Holo 展示字段，组织编号由 Ent 分配。
func orgCreate(ctx context.Context, tx *ent.Tx, op *Operation, r *api.DirectoryItem) (uint32, error) {
	create := tx.OrgUnit.Create().SetTenantID(op.TenantID).
		SetName(r.Name).SetCode(r.Code).SetSortOrder(r.SortOrder).
		SetType(orgunit.Type(r.Type)).SetStatus(orgunit.Status(r.Status)).
		SetIsLegalEntity(r.IsLegalEntity).SetRegistrationNumber(r.RegistrationNumber).
		SetTaxID(r.TaxId).SetAddress(r.Address).SetPhone(r.Phone).SetEmail(r.Email).
		SetDescription(r.Description).SetCreatedBy(op.ActorID).SetCreatedAt(time.Now().UTC())
	// 空选项存储为空外键。
	if r.ParentId != 0 {
		create.SetParentID(r.ParentId)
	}
	if r.LeaderId != 0 {
		create.SetLeaderID(r.LeaderId)
	}
	entity, err := create.Save(ctx)
	if err != nil {
		return 0, err
	}
	return entity.ID, nil
}

// rowPath 沿父编号构造路径，兼容旧记录未保存路径的情形。
func (tr *orgTree) rowPath(r *api.DirectoryItem) string {
	ids := []uint32{r.Id}
	for parent := r.ParentId; parent != 0; parent = tr.nodes[parent].ParentId {
		ids = append(ids, parent)
	}
	// Holo 顶层路径固定为根斜线，其他节点包含自身编号。
	path := ""
	for i := len(ids) - 1; i >= 0; i-- {
		path = entCrud.ComputeTreePath(path, ids[i])
	}
	return path
}

// create 取得数据库主键后在同一事务内设置路径。
func (tr *orgTree) create(ctx context.Context, tx *ent.Tx, op *Operation, r *api.DirectoryItem) (uint32, error) {
	id, err := orgCreate(ctx, tx, op, r)
	if err != nil {
		return 0, err
	}
	r.Id = id
	path := tr.rowPath(r)
	if len(path) > 512 {
		return 0, ErrInvalid
	}
	return id, tx.OrgUnit.UpdateOneID(id).SetPath(path).Exec(ctx)
}

// orgPatch 将字段掩码转换为 Ent 的可选更新参数，未提交的字段保持数据库原值。
func orgPatch[T any](op *Operation, key string, value T) *T {
	if op.Has(key) {
		return &value
	}
	return nil
}

// orgLinks 允许在编辑页显式清空上级或负责人。
func orgLinks(update *ent.OrgUnitUpdateOne, op *Operation, r *api.DirectoryItem) {
	if op.Has("parentId") {
		if r.ParentId == 0 {
			update.ClearParentID()
		} else {
			update.SetParentID(r.ParentId)
		}
	}
	// 负责人独立于上级组织，传 0 时清空关联。
	if op.Has("leaderId") {
		if r.LeaderId == 0 {
			update.ClearLeaderID()
		} else {
			update.SetLeaderID(r.LeaderId)
		}
	}
}

// orgFields 沿用 Holo 的可空字段写入，企业属性仅在明确编辑时更新。
func orgFields(u *ent.OrgUnitUpdateOne, op *Operation, r *api.DirectoryItem) {
	u.SetNillableName(orgPatch(op, "name", r.Name)).SetNillableCode(orgPatch(op, "code", r.Code)).
		SetNillableSortOrder(orgPatch(op, "sortOrder", r.SortOrder)).
		SetNillableType(orgPatch(op, "type", orgunit.Type(r.Type))).
		SetNillableStatus(orgPatch(op, "status", orgunit.Status(r.Status))).
		SetNillableDescription(orgPatch(op, "description", r.Description))
	// 法人信息及联系方式可独立保存。
	u.SetNillableIsLegalEntity(orgPatch(op, "isLegalEntity", r.IsLegalEntity)).
		SetNillableRegistrationNumber(orgPatch(op, "registrationNumber", r.RegistrationNumber)).
		SetNillableTaxID(orgPatch(op, "taxId", r.TaxId)).
		SetNillableAddress(orgPatch(op, "address", r.Address)).
		SetNillablePhone(orgPatch(op, "phone", r.Phone)).
		SetNillableEmail(orgPatch(op, "email", r.Email))
}

// update 仅在改隶时才调整本节点及下级路径。
func (tr *orgTree) update(ctx context.Context, tx *ent.Tx, op *Operation, r *api.DirectoryItem) error {
	update := tx.OrgUnit.UpdateOneID(op.ID).Where(orgunit.TenantID(op.TenantID), orgunit.DeletedAtIsNil()).
		SetUpdatedBy(op.ActorID).SetUpdatedAt(time.Now().UTC())
	orgFields(update, op, r)
	orgLinks(update, op, r)
	if !op.Has("parentId") {
		return update.Exec(ctx)
	}
	// 父节点变化，重算受影响分支的路径。
	path := tr.rowPath(r)
	if len(path) > 512 {
		return ErrInvalid
	}
	if err := update.SetPath(path).Exec(ctx); err != nil {
		return err
	}
	return tr.syncPath(ctx, tx, op, path)
}

// syncPath 只有路径改变才需要更新下级。
func (tr *orgTree) syncPath(ctx context.Context, tx *ent.Tx, op *Operation, path string) error {
	node := tr.nodes[op.ID]
	if node.Path == path || len(node.children) == 0 {
		return nil
	}
	node.Path = path
	return orgRepath(ctx, tx, op, node)
}

// orgRepath 按先父后子顺序计算移动后的路径，一次提交全部变更。
func orgRepath(ctx context.Context, tx *ent.Tx, op *Operation, node *orgNode) error {
	descendants := orgPreorder(node.children)
	paths := map[uint32]string{node.Id: node.Path}
	for _, child := range descendants {
		path := entCrud.ComputeTreePath(paths[child.ParentId], child.Id)
		if len(path) > 512 {
			return ErrInvalid
		}
		paths[child.Id] = path
		child.Path = path
	}
	// 单次参数化更新，限制租户、可见节点及本次变更的后代主键。
	return tx.OrgUnit.Update().Where(orgunit.TenantID(op.TenantID), orgunit.DeletedAtIsNil(),
		orgunit.IDIn(orgIDs(descendants)...)).SetUpdatedAt(time.Now().UTC()).SetUpdatedBy(op.ActorID).
		Modify(func(update *sql.UpdateBuilder) { update.Set(orgunit.FieldPath, orgPathExpr(descendants)) }).Exec(ctx)
}

// orgPathExpr 主键与路径均通过 Ent 参数绑定。
func orgPathExpr(nodes []*orgNode) sql.Querier {
	return sql.ExprFunc(func(b *sql.Builder) {
		b.WriteString("CASE ").Ident(orgunit.FieldID)
		for _, n := range nodes {
			b.WriteString(" WHEN ").Arg(n.Id).WriteString(" THEN ").Arg(n.Path)
		}
		b.WriteString(" ELSE ").Ident(orgunit.FieldPath).WriteString(" END")
	})
}
