// 合并和反向拆回都按双方各自的原始工作展示，原件和账号凭据不入清单。
package directory

import (
	"fmt"
	"slices"
	"time"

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
	z.labelItems(out)
}

// archive 账号只列当前绑定编号，拆回不会重新启用原绑定。
func (z *recordCheck) archive(p *ent.HcmPerPerson, staff map[int64]string, stores map[int64][]string) *api.RecordPairArchive {
	out := &api.RecordPairArchive{Name: p.DisplayName}
	for _, j := range z.side(p.ID).Jobs {
		out.Jobs = append(out.Jobs, &api.RecordPairJob{Reference: fmt.Sprint(j.ID), StaffNumber: staff[j.Owner], Company: j.Company,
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

// labelItems 原工作和原任职均指向当时号主，不用当前根的优先工号代替。
func (z *recordCheck) labelItems(out *api.RecordPairInventory) {
	archive := out.FromArchive
	if z.subject.ID == z.to.ID {
		archive = out.ToArchive
	}
	jobs := map[string]*api.RecordPairJob{}
	for _, job := range archive.Jobs {
		jobs[job.Reference] = job
	}
	// 岗位起止与工作起止分别保存，不能混用。
	segments := z.inventorySegments()
	for _, item := range out.Items {
		item.Name = compareText(archive.Name)
		switch item.Category {
		case "EMPLOYMENT":
			labelJob(item, jobs[item.Reference])
		case "SEGMENT":
			labelSegment(item, segments[item.Reference], jobs)
		}
	}
}

// inventorySegments 以原岗位段编号匹配归属，避免把同一工作的多个岗位混为一项。
func (z *recordCheck) inventorySegments() map[string]*ent.HcmPerSegment {
	segments := map[string]*ent.HcmPerSegment{}
	for _, r := range z.facts.Segments {
		segments[fmt.Sprint(r.ID)] = r
	}
	return segments
}

// labelJob 清单和档案页工作截止均为首个失效日。
func labelJob(item *api.RecordPairItem, job *api.RecordPairJob) {
	if job != nil {
		item.StaffNumber, item.ValidFrom, item.ValidUntil = compareText(job.StaffNumber), compareText(job.ValidFrom), compareText(job.ValidUntil)
	}
}

// labelSegment 任职段按原工作关联，并单独取实际期间。
func labelSegment(item *api.RecordPairItem, seg *ent.HcmPerSegment, jobs map[string]*api.RecordPairJob) {
	if seg == nil {
		return
	}
	item.StaffNumber = compareText(jobs[fmt.Sprint(seg.EmploymentID)].GetStaffNumber())
	item.ValidFrom = compareText(seg.ValidFrom.Format(time.DateOnly))
	if seg.ValidUntil != nil {
		item.ValidUntil = compareText(seg.ValidUntil.Format(time.DateOnly))
	}
}
