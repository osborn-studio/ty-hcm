// 资料版作用到雇主与门店的组合，转入登记仍保留在原雇主的原单下。
package directory

import (
	"encoding/json"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// affectedDockets 先锁整批原单与修订，按每单唯一的登记行筛选，双侧都命中也只计一次。
func (x *fieldQueue) affectedDockets(rows []*ent.HcmPerDocket) ([]*ent.HcmPerDocket, error) {
	if err := x.lockCases(x.ctx); err != nil || !x.withSides {
		return rows, err
	}
	x.targets = map[int64]string{}
	selected := rows[:0]
	x.revisions = x.revisions[:0]
	// 无关雇主的任务、核对及候选也不应进入预览凭证。
	for _, row := range rows {
		hit, err := x.affectedSide(row)
		if err != nil {
			return nil, err
		}
		if hit {
			selected = append(selected, row)
			x.revisions = append(x.revisions, row.RevisionID)
		}
	}
	return selected, nil
}

// affectedSide 必须从本账套当前修订重建接收方，不能用相同的门店号推断两边雇主相同。
func (x *fieldQueue) affectedSide(row *ent.HcmPerDocket) (bool, error) {
	source := x.usesFields(row.CompanyKey, row.OrgID)
	if row.OtherOrgID == nil {
		return source, nil
	}
	root, rev := x.roots[row.CaseID], x.docketRefs.versions[row.RevisionID]
	if !docketRevisionMatches(row, root, rev) || root.CompanyKey != row.CompanyKey || !docketKind(rev.FormKey, row.Kind) {
		return false, ErrConflict
	}
	// 资料权限、公司政策和送审共用原始的调动双方及登记配对。
	var p approvalPayload
	if json.Unmarshal(rev.Payload, &p) != nil || !p.matchesPolicyDocket(row) || p.form() != rev.FormKey {
		return false, ErrConflict
	}
	target := p.Term.OtherSide()
	if target == nil || target.Company == "" || p.Term.Company != row.CompanyKey || p.Term.Store != p.Store {
		return false, ErrConflict
	}
	x.targets[row.RevisionID] = target.Company
	return source || x.usesFields(target.Company, *row.OtherOrgID), nil
}

// usesFields 公司版不影响他公司同编号的门店，也不影响本公司仍独立设置的店。
func (x *fieldQueue) usesFields(company string, org int64) bool {
	return company == x.company && slices.Contains(x.preview.Affected, uint32(org))
}

// counterpartFields 旧指派和核对仍按两侧生效版逐项验权，批量补齐未改动一侧的版本。
func (x *fieldQueue) counterpartFields(rows []*ent.HcmPerDocket) error {
	companies := []string{x.company}
	for _, row := range rows {
		target := x.targets[row.RevisionID]
		if !x.pooled(row, x.tasks[row.RevisionID]) && target != "" && target != row.CompanyKey {
			companies = append(companies, row.CompanyKey, target)
		}
	}
	if len(companies) == 1 {
		return nil
	}
	// 同一公司参与多张单也只加载一遍。
	slices.Sort(companies)
	var err error
	x.fieldPlan.versions, err = perstore.LoadFieldVersions(x.ctx, x.Tx.Client(), x.tenant, slices.Compact(companies))
	return err
}
