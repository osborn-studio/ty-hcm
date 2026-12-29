// 列表按当前账套授权提示入口，具体员工的可办状态仍由详情和提交分别核验。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
	"strings"
	"time"
)

// workAxes 兼岗及结束分派沿用支援授权，晋升换岗沿用调动授权。
func workAxes() []string {
	return []string{"STATUS", "GRADE", "RELATION", "PAY_BASIS", "TRANSFER", "SECONDMENT", "EXIT"}
}

// workAxis 只匹配发起动作，审批和执行资格不能用于新建。
func workAxis(action string) string {
	for _, axis := range workAxes() {
		if termAction(axis) == action {
			return axis
		}
	}
	return ""
}

// workSubmit 列表与详情沿用实际表单的提交节点、阶段和字段用途。
func workSubmit(q policy.Request, axis string) policy.Request {
	var t approvalTicket
	t.body.Term = &perstore.TermProof{Axis: axis, Service: "PER_MOVE"}
	q.Menu, q.Action, q.Flow, q.Node, q.State = "personnel", "entry", "submit", "submit", "DRAFT"
	t.termFields(&q)
	return q
}

// workSubmitAllowed 校验完整的同店授权，调薪不能拼接读写权限。
func workSubmitAllowed(q policy.Request, p filePermit) bool {
	if strings.TrimSpace(q.Actor) == "" || !configObjectMatches(q, p.item, p.row) {
		return false
	}
	q.Objects = []string{p.row.ObjectID}
	if q.Action == "pay_change" {
		return salaryWriter(q, []policy.Grant{approvalGrant(q, p.profile, p.row)})
	}
	return approvalAllowed(q, p.profile, p.row)
}

// listCapabilities 两版能力接口均先核对同一份授权，有调薪资格时再批量核对资料版。
func (r personnelRead) listCapabilities(ctx context.Context) (*api.PersonnelCapabilitiesReply, error) {
	out, err := personnelProjection(r.q, r.cat, r.proof)
	if err != nil {
		return nil, err
	}
	stores := r.payStores(out.Items)
	if len(stores) == 0 {
		return out, nil
	}
	allowed, err := r.salaryStores(ctx, stores)
	if err != nil {
		return nil, err
	}
	// 未配置或不可填写工资的门店不能用于办理调薪。
	out.Items = slices.DeleteFunc(out.Items, func(v *api.PersonnelCapability) bool {
		return v.Action == "pay_change" && !allowed[stores[v.ObjectId]]
	})
	if len(out.Items) == 0 {
		return nil, roles.ErrForbidden
	}
	return out, nil
}

// payStores 门店编号只从已核准调薪目录中取，不接受客户端指定。
func (r personnelRead) payStores(items []*api.PersonnelCapability) map[string]int64 {
	stores := map[string]int64{}
	for _, item := range items {
		if item.Action == "pay_change" {
			stores[item.ObjectId] = 0
		}
	}
	if len(stores) == 0 {
		return nil
	}
	for _, v := range r.cat.Items {
		if v.Resource != "personnel" || v.Action != "pay_change" {
			continue
		}
		// 同一对象在不同事项中可以指向不同门店。
		for _, obj := range v.Objects {
			if _, ok := stores[obj.ID]; ok {
				stores[obj.ID] = numericStore(obj.Key)
			}
		}
	}
	return stores
}

// salaryStores 一次查当日岗位，一次取现行公司和门店资料版。
func (r personnelRead) salaryStores(ctx context.Context, stores map[string]int64) (map[int64]bool, error) {
	day, err := time.Parse(time.DateOnly, r.q.Date)
	if err != nil {
		return nil, err
	}
	q := perstore.Lookup{Tenant: r.q.Tenant, Book: r.q.Book, Day: day}
	ids := slices.Collect(maps.Values(stores))
	rows, err := q.EntryScopePosts(ctx, r.db, ids)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return r.salaryMatrices(ctx, rows)
}

// salaryMatrices 同店多家公司分别取本店生效矩阵，不借用其他门店的字段许可。
func (r personnelRead) salaryMatrices(ctx context.Context, rows []*ent.HcmPerPostVersion) (map[int64]bool, error) {
	var companies []string
	for _, v := range rows {
		companies = append(companies, v.CompanyKey)
	}
	fields, err := perstore.LoadFieldVersions(ctx, r.db, r.q.Tenant, companies)
	if err != nil {
		return nil, err
	}
	// 仅投影真实雇主允许填写工资的门店。
	allowed := map[int64]bool{}
	for _, v := range rows {
		f, ok := fields.Resolve(v.CompanyKey, v.OrgID)
		if ok && v.CompanyKey == v.EmployerKey && f.Matrix.Allows("handle", "salary", true) {
			allowed[v.OrgID] = true
		}
	}
	return allowed, nil
}
