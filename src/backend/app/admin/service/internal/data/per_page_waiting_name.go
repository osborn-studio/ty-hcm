// 待填写新人仅在没有本人填写姓名时使用本单开户姓名。
package data

import (
	"context"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	u "go-wind-admin/app/admin/service/internal/data/ent/user"
)

// issuedName 只取专用账号发单时的姓名，不加载登录名和联系方式。
type issuedName struct {
	Docket int64  // 新人原单
	Name   string // 发单时填写的姓名
}

// pendingNames 先按本单的姓名权限限定查询范围，不允许通过账号恢复已清除的姓名。
func pendingNames(ctx context.Context, tx *ent.Tx, rows []*PageRead) error {
	byCase := map[int64]*PageRead{}
	var ids []int64
	for _, p := range rows {
		d := p.Doc
		if _, filled := p.form.Fields["name"]; p.Name && !filled && d.Stage == "FILL" && d.PersonID == nil {
			byCase[d.CaseID] = p
			ids = append(ids, d.CaseID)
		}
	}
	// 返聘人员和没有姓名查看权的原单不关联待激活入口。
	if len(ids) == 0 {
		return nil
	}
	return loadIssuedNames(ctx, tx, ids, byCase)
}

// loadIssuedNames 只允许本账套发单生成的专用入口，停用或改绑后不再补姓名。
func loadIssuedNames(ctx context.Context, tx *ent.Tx, ids []int64, byCase map[int64]*PageRead) error {
	d := byCase[ids[0]].Doc
	var names []issuedName
	err := tx.HcmPerEntryAccess.Query().Where(a.TenantID(d.TenantID), a.BookID(d.BookID), a.CaseIDIn(ids...), a.Dedicated(true), a.StateIn("PENDING", "WRITABLE")).Modify(joinIssuedNames).Scan(ctx, &names)
	if err != nil {
		return err
	}
	for _, v := range names {
		if p := byCase[v.Docket]; p.Doc.BookID == d.BookID {
			p.Employee = v.Name
		}
	}
	return nil
}

// joinIssuedNames 账号和填写入口必须属于同一企业，已删除账号不能提供姓名。
func joinIssuedNames(q *sql.Selector) {
	user := sql.Table(u.Table)
	q.Join(user).On(q.C(a.FieldUserID), user.C(u.FieldID)).On(q.C(a.FieldTenantID), user.C(u.FieldTenantID))
	q.Where(sql.IsNull(user.C(u.FieldDeletedAt)))
	q.Select().AppendSelectAs(q.C(a.FieldCaseID), "docket").AppendSelectAs(user.C(u.FieldRealname), "name")
}
