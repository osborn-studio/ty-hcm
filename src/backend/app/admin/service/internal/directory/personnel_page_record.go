// 档案入口按已知档案全部历史工作核权，选另一份档案后仍由合拆命令复查双方。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"maps"
	"slices"
)

// recordActions 已有合并来源时只提示拆回，不能重复合并。
func (d pageDetail) recordActions(person *ent.HcmPerPerson) error {
	id := person.ID
	rows, err := d.Tx.HcmPerPerson.Query().Where(p.TenantID(d.job.TenantID), p.CanonicalID(id)).All(d.ctx)
	if err != nil {
		return err
	}
	ids := []int64{id}
	action := "MERGE"
	for _, row := range rows {
		if row.PersonKey == d.me.Person {
			return nil
		}
		ids = append(ids, row.ID)
		action = "SPLIT"
	}
	// 合并后的历史工作必须一并核对，不能只查当前主岗。
	jobs, err := d.Tx.HcmPerEmployment.Query().Where(j.TenantID(d.job.TenantID), j.PersonIDIn(ids...)).All(d.ctx)
	if err != nil {
		return err
	}
	return d.recordStores(jobs, recordCandidate{person, rows, action})
}

// recordCandidate 保留当前根和原档方向，不用工作号代替永久档案号。
type recordCandidate struct {
	root     *ent.HcmPerPerson   // 当前根
	children []*ent.HcmPerPerson // 归入该根的原档
	action   string              // 允许方向
}

// recordStores 批量加载两份档案在本账套中涉及的所有门店。
func (d pageDetail) recordStores(jobs []*ent.HcmPerEmployment, candidate recordCandidate) error {
	companies := map[int64]string{}
	for _, job := range jobs {
		companies[job.ID] = job.EmployerKey
	}
	rows, err := d.Tx.HcmPerSegment.Query().Where(s.TenantID(d.job.TenantID), s.EmploymentIDIn(slices.Collect(maps.Keys(companies))...), s.ReplacedByIsNil()).All(d.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	t := &approvalTicket{ticket: &ticket{workSession: d.workSession}}
	t.body.Pair = &recordBasis{}
	// 使用原合拆授权的公司与门店双重核对。
	for _, v := range rows {
		w := recordWork{v.EmploymentID, companies[v.EmploymentID], fmt.Sprint(v.OrgID), v.OriginBookID}
		t.body.Pair.Scope = append(t.body.Pair.Scope, w)
	}
	if d.recordAllowed(t) {
		return d.recordLinks(candidate)
	}
	return nil
}

// recordAllowed 单一动作必须同时覆盖所有段及其所需字段。
func (d pageDetail) recordAllowed(t *approvalTicket) bool {
	q := d.row.Request
	q.Menu = "personnel"
	q.Action, q.Flow, q.Node, q.State, q.Group = "entry", "submit", "submit", "DRAFT", ""
	if t.body.Term == nil {
		t.body.Term = &perstore.TermProof{Axis: "RESOLUTION"}
	}
	t.termFields(&q)
	if t.pairAuthority(d.me, q) == "" {
		return false
	}
	// 有处置权还须逐店核资料权限。
	for _, w := range t.body.Pair.Scope {
		org, err := per.RecordID(w.Store)
		v, ok := d.versions.Resolve(w.Company, org)
		if err != nil || !ok || !v.Matrix.Allows("handle", "identity.number", false) || !v.Matrix.Allows("handle", "name", false) {
			return false
		}
	}
	return true
}
