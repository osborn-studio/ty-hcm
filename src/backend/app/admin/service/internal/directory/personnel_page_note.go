// 日名册备注在原行授权、主核算和独立写入资格下追加工作版。
package directory

import (
	"context"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// selectedWork 只在本次授权且与快照一致的当前页定位。
func (r *dailyRead) selectedWork(in *api.DailyRosterRequest) (per.DailyWork, error) {
	q := DailyRequest(in)
	if in.Key == "" || in.Snapshot == "" || len(in.Fields) > 0 || in.RequestId != "" {
		return per.DailyWork{}, roles.ErrInvalid
	}
	list, snapshot, err := r.basis.currentList(q)
	if err != nil {
		return per.DailyWork{}, err
	}
	if snapshot != in.Snapshot {
		return per.DailyWork{}, roles.ErrConflict
	}
	r.active = list.Active
	// 显式原页也支持两家公司切换。
	for _, line := range list.Window(max(q.Page, 1), q.Size) {
		for _, w := range r.companyWorks(line) {
			if w.Kind != "ENTRY" && rosterSeal("daily-line", snapshot, dailyIdentity(w)) == in.Key {
				return w, nil
			}
		}
	}
	return per.DailyWork{}, roles.ErrForbidden
}

// selectedPage 备注与原件都重新读取当前账套和对应字段矩阵。
func (x *rosterSession) selectedPage(s SelfAccess, in *api.DailyRosterRequest, vault data.SecretRepo) (pageDetail, error) {
	r, err := x.readDay(s, DailyRequest(in), vault)
	if err != nil {
		return pageDetail{}, err
	}
	w, err := r.selectedWork(in)
	if err != nil {
		return pageDetail{}, err
	}
	// 快照中的工作仍必须具备有效资料版。
	a := r.rows[dailyIdentity(w)]
	v, ok := r.versions.Resolve(a.Company, a.Org)
	if !ok || r.jobs[w.Segment] == nil {
		return pageDetail{}, roles.ErrForbidden
	}
	day, err := time.Parse(time.DateOnly, r.span.From)
	return pageDetail{r, r.jobs[w.Segment], a, v.Matrix, &api.DailyRosterLine{Key: in.Key}, day}, err
}

// canNote 与旧备注复用写权、字段版本、当前账号和主核算检查。
func (d pageDetail) canNote() bool {
	a := d.row
	if !d.isCurrent() || a.Work.Kind != "PRIMARY" || !d.readable("note") || a.Work.Root == a.Request.Actor {
		return false
	}
	if d.noteBook(uint32(a.Org)) != nil {
		return false
	}
	v, ok := d.versions.Resolve(a.Company, a.Org)
	if !ok {
		return false
	}
	// 只用当前门店同一条授予，拒绝已由 filePermits 排除。
	for _, p := range d.filePermits("note") {
		grant, ok := d.access.rosterPermit(p.row, p.item, "ACTIVE")
		if ok && p.matches(fmt.Sprint(a.Org), a.Request.Group) && grant.limitFields(a.Company, v).allowed(a.Request) {
			return true
		}
	}
	return false
}

// isCurrent 仅允许今日正在任职的工作提供办理入口。
func (d pageDetail) isCurrent() bool {
	return d.row.Request.State == "ACTIVE" && d.span.From == d.basis.Today
}

// noteAction 只有可办时才返回原查询定位。
func (d pageDetail) noteAction() {
	if d.item.NoteVersion != "" && d.canNote() {
		d.item.NoteTarget = d.input
		d.item.Actions = append(d.item.Actions, "note")
	}
}

// saveDailyNote 旧定位与日行定位不得混用。
func (s SelfAccess) saveDailyNote(ctx context.Context, in *api.PersonnelNoteRequest) (*api.PersonnelRosterItem, error) {
	if in.Target != nil || !validKey(in.RequestId) {
		return nil, roles.ErrInvalid
	}
	return rosterTransaction(ctx, s, personnelCommand, func(x *rosterSession) (*api.PersonnelRosterItem, error) {
		d, err := x.selectedPage(s, in.Daily, x.noteRepo())
		if err != nil {
			return nil, err
		}
		if !d.canNote() {
			return nil, roles.ErrForbidden
		}
		return d.writeDailyNote(in)
	})
}

// writeDailyNote 锁定本人的当前根和工作后复用旧备注命令及密封。
func (d pageDetail) writeDailyNote(in *api.PersonnelNoteRequest) (*api.PersonnelRosterItem, error) {
	person, err := d.Tx.HcmPerPerson.Get(d.ctx, d.job.PersonID)
	if err != nil {
		return nil, err
	}
	if err = checkPersonnelLock(data.LockPERPerson(d.ctx, d.Tx, person)); err != nil {
		return nil, err
	}
	// selectedWork 已核过原命令快照，写入时再核备注版。
	d.snapshot = in.Daily.Snapshot
	d.query = &api.PersonnelRosterQuery{Day: d.span.From, Snapshot: in.Daily.Snapshot}
	edition, err := d.appendWorkNote(in, d.job.ID, d.self.WorkNoteSeal(d.noteRepo()))
	if err != nil {
		return nil, err
	}
	return &api.PersonnelRosterItem{Key: in.Daily.Key, Version: fmt.Sprint(edition)}, nil
}
