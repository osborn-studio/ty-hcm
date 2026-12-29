// 未建档的入职原单只在没有填写姓名时使用本单开户姓名。
package data

import (
	"cmp"
	"context"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	u "go-wind-admin/app/admin/service/internal/data/ent/user"
)

// issuedName 只取专用账号发单时的姓名，不加载登录名和联系方式。
type issuedName struct {
	Docket int64  // 新人原单
	Name   string // 发单时填写的姓名
}

// pendingNames 按字段权限和办理进度分组，不覆盖本人已填姓名或正式档案姓名。
func pendingNames(ctx context.Context, tx *ent.Tx, rows []*PageRead) error {
	byCase := map[int64]*PageRead{}
	scope := issuedScope(rows, byCase)
	if len(byCase) == 0 {
		return nil
	}
	d := rows[0].Doc
	var names []issuedName
	err := tx.HcmPerEntryAccess.Query().Where(a.TenantID(d.TenantID), a.BookID(d.BookID), a.Dedicated(true), scope).Modify(joinIssuedNames).Scan(ctx, &names)
	if err != nil {
		return err
	}
	// 只回填已经通过姓名核权的原单。
	for _, v := range names {
		if p := byCase[v.Docket]; p != nil && p.Doc.BookID == d.BookID {
			p.Employee = v.Name
		}
	}
	return nil
}

// issuedScope 执行受阻仍可继续办理，取消单则只认有取消到期依据的专用入口。
func issuedScope(rows []*PageRead, byCase map[int64]*PageRead) predicate.HcmPerEntryAccess {
	var active, closed []int64
	for _, p := range rows {
		d := p.Doc
		if _, filled := p.form.Fields["name"]; !p.Name || filled || d.PersonID != nil {
			continue
		}
		// 没办成的单据按执行结论判断，登记阶段可能还在待到岗。
		switch cmp.Or(p.Stage, d.Stage) {
		case "FILL", "FAILED":
			active = append(active, d.CaseID)
		case "CANCELLED", "TERMINATED":
			closed = append(closed, d.CaseID)
		default:
			continue
		}
		byCase[d.CaseID] = p
	}
	// 到期回收专号不清除姓名，激活换代和改绑作废的旧入口不得参与。
	live := a.And(a.CaseIDIn(active...), a.StateIn("PENDING", "WRITABLE", "READ_ONLY"))
	history := a.And(a.CaseIDIn(closed...), a.StateIn("CANCELLED", "INVALID"), a.ExpiresAtNotNil())
	return a.Or(live, history)
}

// joinIssuedNames 账号和填写入口必须属于同一企业，已删除账号不能提供姓名。
func joinIssuedNames(q *sql.Selector) {
	user := sql.Table(u.Table)
	q.Join(user).On(q.C(a.FieldUserID), user.C(u.FieldID)).On(q.C(a.FieldTenantID), user.C(u.FieldTenantID))
	q.Where(sql.IsNull(user.C(u.FieldDeletedAt)))
	q.Select().AppendSelectAs(q.C(a.FieldCaseID), "docket").AppendSelectAs(user.C(u.FieldRealname), "name")
}
