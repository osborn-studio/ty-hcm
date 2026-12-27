// 未送审的直接发单只在权限范围内展示原单定位，密封的用工安排在实际办理时读取。
package directory

import (
	"encoding/json"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
)

// issuedEntry 固定审批当次核准的版本，不将工资或证件资料复制到修订。
type issuedEntry struct {
	Offer   int64 // 原单密封的发单安排
	Post    int64 // 岗位名册版本
	Duty    int64 // 算薪责任资料版本
	Payroll int64 // 工资组合版本
}

// issuedDraft 只接受同一门店、同一登记修订的发单，空载荷本身不构成授权。
func (t *approvalTicket) issuedDraft() bool {
	r := t.row
	if t.owners == nil || r.SubjectKey == nil || r.ApprovalState != "DRAFT" {
		return false
	}
	d := t.owners.docket
	owner := t.owners.forRevision(r)
	var refs data.EntryRefs
	if owner.BindingID <= 0 || d.EffectiveOn == nil || json.Unmarshal(d.Form, &refs) != nil || refs.Offer <= 0 {
		return false
	}
	store := *r.SubjectKey
	day := d.EffectiveOn.Format(time.DateOnly)
	// 来自核准门店的对象必须唯一，审批办理再按实际动作核查授权。
	t.body.entryPayload = entryPayload{Issued: &issuedEntry{Offer: refs.Offer}, Owner: owner.PersonKey, Store: store, Object: t.issuedObject(store),
		Segment: fmt.Sprintf("ENTRY-%d", d.CaseID), Data: &api.PersonnelDraftData{EmployerKey: &d.CompanyKey, ArrivalDate: &day}}
	return t.decodeProgress(owner) && t.matchesDocket(d)
}

// issuedObject 反查与 entryStore 使用同一个人员目录，不信任登记键或手填对象号。
func (x *workSession) issuedObject(store string) string {
	var id string
	for _, it := range personnelItems(x.team.Catalog) {
		if it.Action != "entry" {
			continue
		}
		for _, o := range it.Objects {
			if o.Key != store || o.Kind != "STORE" || o.Group != "" {
				continue
			}
			// 多个不同授权对象指向同店时不选择任意一个。
			if id != "" && id != o.ID {
				return ""
			}
			id = o.ID
		}
	}
	return id
}
