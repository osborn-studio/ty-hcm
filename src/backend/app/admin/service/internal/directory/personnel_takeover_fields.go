// 交接须同时核实公司和门店资料矩阵、具体办理动作与代录字段。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"time"
)

// handoverFields 缺少版本时不能推断任何办理资料已授权。
func (t *approvalTicket) handoverFields(d *ent.HcmPerDocket, m *scopeproof.Colleague) ([]perstore.FieldVersion, error) {
	companies, err := t.docketCompanies(d)
	if err != nil {
		return nil, err
	}
	versions, err := perstore.LoadFieldVersions(t.ctx, t.Tx.Client(), d.TenantID, companies)
	if err != nil {
		return nil, err
	}
	// 组装已核准的两侧版本，同店同公司只有一侧。
	fields, err := handoverVersions(d, versions, companies)
	if err != nil {
		return nil, err
	}
	if d.FillMode == "PROXY" && d.Stage != "ARRIVAL" && !t.proxyHandover(d, m, fields[0]) {
		return nil, ErrForbidden
	}
	return fields, nil
}

// handoverVersions 两侧资料权限均应允许经办人读取核对身份所需的姓名、工号。
func handoverVersions(d *ent.HcmPerDocket, versions perstore.FieldVersions, companies []string) ([]perstore.FieldVersion, error) {
	var fields []perstore.FieldVersion
	for i, company := range companies {
		store := d.OrgID
		if i > 0 {
			store = valueOf(d.OtherOrgID)
		}
		v, ok := versions.Resolve(company, store)
		if !ok || !v.Matrix.Allows("handle", "name", false) || !v.Matrix.Allows("handle", "staffNo", false) {
			return nil, ErrForbidden
		}
		fields = append(fields, v)
	}
	return fields, nil
}

// proxyHandover 重新核实本步可填写集合和一条完整代录授权。
func (t *approvalTicket) proxyHandover(d *ent.HcmPerDocket, m *scopeproof.Colleague, fields perstore.FieldVersion) bool {
	var keys []string
	if json.Unmarshal(d.AllowedFields, &keys) != nil || len(keys) == 0 {
		return false
	}
	req := t.approvalRequest(m, "proxyFill", "", d.Stage)
	req.Flow = ""
	req.Fields = map[string]string{}
	for _, k := range keys {
		if !fields.Matrix.Allows("proxyFill", k, true) {
			return false
		}
		req.Fields[k] = "write"
	}
	return t.storePermit(m, req, t.body.Store)
}

// candidateStores 只对同名全组取当前主店和关联登记，不按申请侧可见范围裁剪。
func (t *approvalTicket) candidateStores(op *perstore.Takeover, rows []*ent.HcmPerPerson) error {
	zone, err := time.LoadLocation(t.team.Book.TimeZone)
	if err != nil {
		return err
	}
	// 按当前账套日核实候选人及其归并身份所在门店。
	now := t.Now.In(zone)
	set := perstore.CandidateScope{Tenant: t.row.TenantID, Day: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), InProgress: CandidateDockets(t.ctx, t.Tx, t.row.TenantID)}
	for _, v := range rows {
		set.People = append(set.People, v.ID)
		if v.CanonicalID != nil {
			set.People = append(set.People, *v.CanonicalID)
		}
	}
	if err = set.Load(t.ctx, t.Tx); err != nil {
		return err
	}
	return t.coverNameStores(op, set.Stores)
}

// coverNameStores 接手人须有权看到全部候选范围，资料更正另核本人现行工作。
func (t *approvalTicket) coverNameStores(op *perstore.Takeover, stores []int64) error {
	op.Stores = stores
	if t.owners.docket.Kind == "IDENTITY" {
		return t.profileNameStores(op)
	}
	if !t.coversCandidates(t.team.Members[op.Next.MemberID], stores) {
		return ErrForbidden
	}
	return nil
}

// CandidateDockets 与组织变动共用当前版和执行凭据，缺引用或凭据不全仍保护两侧门店。
func CandidateDockets(ctx context.Context, tx *ent.Tx, tenant int64) perstore.DocketFilter {
	x := personnelImpact{tenant: tenant, tx: tx}
	return func(rows []*ent.HcmPerDocket) ([]*ent.HcmPerDocket, error) {
		return x.inProgress(ctx, rows, docketFinished)
	}
}

// docketConclusion 资料配置还需识别登记已经取消、审批修订仍保留的入职。
type docketConclusion func(*ent.HcmPerDocket, *ent.HcmCase, *ent.HcmRevision, *ent.HcmExecution) bool

// inProgress 在调用方事务内批量核对这些登记的原单、当前版及办结依据。
func (x personnelImpact) inProgress(ctx context.Context, rows []*ent.HcmPerDocket, finished docketConclusion) ([]*ent.HcmPerDocket, error) {
	refs := docketRefs{personnelImpact: x, roots: map[int64]*ent.HcmCase{}, versions: map[int64]*ent.HcmRevision{}, actions: map[int64]*ent.HcmExecution{}}
	for _, row := range rows {
		refs.cases = append(refs.cases, row.CaseID)
		refs.revisions = append(refs.revisions, row.RevisionID)
	}
	// 与组织检查相同的原单、修订、执行顺序，不在循环中查询。
	if err := refs.lockCases(ctx); err != nil {
		return nil, err
	}
	if err := refs.lockActions(ctx); err != nil {
		return nil, err
	}
	var open []*ent.HcmPerDocket
	for _, row := range rows {
		if !finished(row, refs.roots[row.CaseID], refs.versions[row.RevisionID], refs.actions[row.RevisionID]) {
			open = append(open, row)
		}
	}
	return open, nil
}

// coversCandidates 逐门店分别核对完整授权，不能从本单权推定另一店资格。
func (t *approvalTicket) coversCandidates(m *scopeproof.Colleague, stores []int64) bool {
	for _, id := range stores {
		if id == t.owners.docket.OrgID {
			continue
		}
		if m == nil || !t.coversStore(m, fmt.Sprint(id)) {
			return false
		}
	}
	return true
}

// coversStore 门店号须存在于核准目录，才能向对应授权发起许可判断。
func (t *approvalTicket) coversStore(m *scopeproof.Colleague, store string) bool {
	req := t.approvalRequest(m, "entry", "submit", "DRAFT")
	for _, row := range m.Rows {
		if row.Kind == "STORE" && row.Key == store && row.Group == "" && t.entryStore(row.ObjectID) == store {
			req.Objects = []string{row.ObjectID}
			if t.storePermit(m, req, store) {
				return true
			}
		}
	}
	return false
}
