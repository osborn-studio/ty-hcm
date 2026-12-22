// 组内人员使用原核准身份，雇佣及任职字段复用原业务掩码。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"strings"
)

// application 原始申请与行摘要通过组记录关联，导入不写正式关系。
func (a *applyRun) application(x *importSession, g *ent.HcmPerGroup, data perfile.Group) (applicationRef, error) {
	if groupOrigin(data).Tab == "历史" {
		return a.historyApplication(x, g, data)
	}
	e, err := x.importEntry(groupOrigin(data))
	if err != nil {
		return applicationRef{}, err
	}
	// 先核对完整业务字段再定位已受理的原单。
	if err = importFields(e, data); err != nil {
		return applicationRef{}, err
	}
	prev, err := a.previous(x, g, data)
	if err != nil || prev.revision != 0 {
		return prev, err
	}
	return a.writeTarget(e, g)
}

// draftRef 不以浏览器提交的单号作为申请引用。
func draftRef(d *api.PersonnelDraftReply) (applicationRef, error) {
	c, err := per.RecordID(d.CaseId)
	if err != nil {
		return applicationRef{}, err
	}
	r, err := per.RecordID(d.RevisionId)
	return applicationRef{c, r, "ACCEPTED"}, err
}

// importEntry 在同一事务核验外部人员号、来源版本与原始范围。
func (x *importSession) importEntry(row perfile.Row) (*entrySession, error) {
	v := row.Values
	version, err := per.RecordID(v["来源版本"])
	if err != nil || !matchKey(v["来源键"]) {
		return nil, roles.ErrConflict
	}
	q := perstore.Lookup{Tenant: x.access.q.Tenant, Book: x.Actor.BookID, Day: x.validToday(), Store: x.store, Key: v["来源键"], Version: version}
	company, sum, err := q.ImportOrigin(x.ctx, x.Tx.Client(), v)
	if err != nil {
		return nil, err
	}
	// 原单主体与授权原人保持一致。
	request := &api.PersonnelDraftRequest{ObjectId: x.object, Origin: "MANUAL", SourceKey: q.Key, SourceVersion: v["来源版本"]}
	owner := flow.Actor{MemberID: x.Actor.MembershipID, BindingID: x.binding, PersonKey: x.access.q.Actor}
	return &entrySession{workSession: x.workSession, access: x.access, store: x.store, owner: owner, input: request, company: company, digest: sum}, nil
}

// importFields 同组同一业务字段不允许由另一行静默覆盖。
func importFields(e *entrySession, g perfile.Group) error {
	seen := map[string]bool{}
	d := &api.PersonnelDraftData{}
	var fields []string
	for _, r := range g.Rows {
		if seen[r.Tab] || r.Clear != "" || r.Tab == "历史" {
			return roles.ErrConflict
		}
		// 每种入职资料只能映射到一个对应对象。
		seen[r.Tab] = true
		if err := mapEntryFields(d, r, &fields); err != nil {
			return err
		}
	}
	if !seen["人员"] {
		return roles.ErrConflict
	}
	return e.setImportFields(d, fields)
}

// setImportFields 主申请的雇主与核准来源一致，门店仍以当前授权为准。
func (e *entrySession) setImportFields(d *api.PersonnelDraftData, fields []string) error {
	if d.EmployerKey != nil && d.GetEmployerKey() != e.company {
		return roles.ErrConflict
	}
	if len(fields) > 0 {
		e.input.Data, e.input.UpdateMask = d, strings.Join(fields, ",")
	}
	return nil
}

// mapEntryFields 只写入申请已定义的业务字段，其余资料保留在组原件中。
func mapEntryFields(d *api.PersonnelDraftData, r perfile.Row, fields *[]string) error {
	v := r.Values
	if d.ArrivalDate != nil && v["开始日"] != "" && d.GetArrivalDate() != v["开始日"] {
		return roles.ErrConflict
	}
	add := func(key, col string, p **string) {
		if value := v[col]; value != "" && *p == nil {
			*p = &value
			*fields = append(*fields, key)
		}
	}
	add("staffNo", "工号", &d.StaffNo)
	add("employerKey", "雇主", &d.EmployerKey)
	add("arrivalDate", "开始日", &d.ArrivalDate)
	// 只有任职信息可以提供岗位、工作地及工资组。
	add("worksiteKey", "工作地", &d.WorksiteKey)
	add("positionKey", "岗位", &d.PositionKey)
	add("payGroup", "工资组", &d.PayGroup)
	return nil
}
