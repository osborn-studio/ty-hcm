// 合并和反向拆回都按双方各自的原始工作展示，原件和账号凭据不入清单。
package directory

import (
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// inspectPair 逐档展示前复核经办、独立审批和委托人在全部公司门店的字段资格。
func (z *recordCheck) inspectPair() (*api.RecordPairInventory, error) {
	if err := z.parties(); err != nil {
		return nil, err
	}
	k := &z.check
	k.From.Authorized, k.To.Authorized = true, true
	if !k.authorized() {
		return nil, ErrForbidden
	}
	return z.inventory(), nil
}

// archives 从锁内已核主号和任职段一次建立索引，不改写历史工号。
func (z *recordCheck) archives(out *api.RecordPairInventory) {
	staff := map[int64]string{}
	for _, r := range z.facts.Owners {
		staff[r.ID] = r.StaffNo
	}
	stores := map[int64][]string{}
	for _, w := range z.body.Pair.Scope {
		if !slices.Contains(stores[w.Job], w.Store) {
			stores[w.Job] = append(stores[w.Job], w.Store)
		}
	}
	// 每侧按工作列示，合并后公司首选工号由单独的公司清单呈现。
	out.FromArchive = z.archive(z.from, staff, stores)
	out.ToArchive = z.archive(z.to, staff, stores)
}

// archive 账号只列当前绑定编号，拆回不会重新启用原绑定。
func (z *recordCheck) archive(p *ent.HcmPerPerson, staff map[int64]string, stores map[int64][]string) *api.RecordPairArchive {
	out := &api.RecordPairArchive{Name: p.DisplayName}
	for _, j := range z.side(p.ID).Jobs {
		out.Jobs = append(out.Jobs, &api.RecordPairJob{StaffNumber: staff[j.Owner], Company: j.Company,
			ValidFrom: j.From, ValidUntil: j.Until, Stores: stores[j.ID], Active: j.Active})
	}
	// 只向当次获授权的实际经办和审批人提示将清退的绑定。
	for _, b := range z.facts.Bindings {
		if b.PersonKey != p.PersonKey || b.EndedAt != nil {
			continue
		}
		ref := fmt.Sprint(b.ID)
		out.ActiveBindings = append(out.ActiveBindings, ref)
		if p.ID == z.subject.ID {
			out.EndingBindings = append(out.EndingBindings, ref)
		}
	}
	return out
}
