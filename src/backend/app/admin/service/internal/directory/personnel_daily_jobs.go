// 工作、状态和工号取查询日交集，已确认离职取实际最后工作日。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// dailyJobs 只加载所选页签需要的正式工作。
func (r *dailyRead) dailyJobs(q per.DailyQuery) error {
	if q.Tab == "PENDING" {
		return nil
	}
	if q.Tab != "EXITED" {
		if err := r.jobsAt(q, "ACTIVE"); err != nil {
			return err
		}
	}
	if q.Tab == "ALL" || q.Tab == "EXITED" {
		return r.jobsAt(q, "EXITED")
	}
	return nil
}

// jobsAt 在职按日，已离职只取覆盖最后工作日的原任职段。
func (r *dailyRead) jobsAt(q per.DailyQuery, view string) error {
	r.query = &api.PersonnelRosterQuery{View: view, StaffNo: q.Search}
	f := r.newRosterFacts()
	if err := f.find(); err != nil || len(f.segments) == 0 {
		return err
	}
	for _, load := range []func() error{f.employments, f.dailyExitPeriods, f.dailyPeople, f.origins} {
		if err := load(); err != nil {
			return err
		}
	}
	// 原件和人员归根均按这一批的版本检查。
	for _, s := range f.segments {
		if err := r.dailySegment(f, s); err != nil {
			return err
		}
	}
	return nil
}

// dailyExitPeriods 已离职只认确认后的实际终止日，全部页签只需为在职工作批量读取一次截止。
func (f *rosterFacts) dailyExitPeriods() error {
	if f.query.View == "EXITED" {
		return nil
	}
	return f.exitPeriods()
}

// dailySegment 不以在职工作或未来失效日期推断已离职。
func (r *dailyRead) dailySegment(f *rosterFacts, s *ent.HcmPerSegment) error {
	j := f.jobs[s.EmploymentID]
	if j == nil || f.people[j.PersonID] == nil {
		return roles.ErrConflict
	}
	// 最后工作日次日起主岗、兼岗和支援一起移出在册，不等停权任务或交接确认。
	s, j = f.rosterWork(s, j)
	span, ok := rosterClip(orgfacts.Period{Until: r.span.Until}, rosterSpan(s.ValidFrom, s.ValidUntil), rosterSpan(j.ValidFrom, j.ValidUntil))
	if !ok {
		return nil
	}
	day, state := r.dailyDay(f.query.View, j, s)
	// 主岗替换后不能把旧段计为在职。
	if day == "" || !atDay(day, span) {
		return nil
	}
	w, err := f.newDailyWork(s, j, span, day)
	if err != nil {
		return err
	}
	return r.offer(w, s.OrgID, state, j)
}

// dailyDay 已确认离职只取末段。
func (r *dailyRead) dailyDay(view string, j *ent.HcmPerEmployment, s *ent.HcmPerSegment) (string, string) {
	day, state := r.span.From, "ACTIVE"
	if view == "EXITED" {
		if j.ExitRef == nil || s.ValidUntil == nil || j.ValidUntil == nil || !s.ValidUntil.Equal(*j.ValidUntil) || s.ValidUntil.Format(time.DateOnly) > day {
			return "", ""
		}
		day, state = j.ValidUntil.AddDate(0, 0, -1).Format(time.DateOnly), "EXIT"
	}
	return day, state
}

// newDailyWork 真实入职日独立于本次启用日和岗位生效日。
func (f *rosterFacts) newDailyWork(s *ent.HcmPerSegment, j *ent.HcmPerEmployment, span orgfacts.Period, day string) (per.DailyWork, error) {
	rev, e := f.revisions[s.RevisionID], f.effects[s.RevisionID]
	if rev == nil || e == nil || rev.BookID != s.OriginBookID || e.BookID != rev.BookID {
		return per.DailyWork{}, roles.ErrConflict
	}
	w := per.DailyWork{Root: f.people[j.PersonID].PersonKey, ID: s.ID, Job: j.EmploymentNo, Segment: s.SegmentNo, Kind: s.Kind, From: span.From, Until: span.Until, Entry: j.ValidFrom.Format(time.DateOnly)}
	if j.HiredOn != nil {
		w.Entry = j.HiredOn.Format(time.DateOnly)
	}
	if j.ExitRef != nil && j.ValidUntil != nil {
		w.Confirmed = true
		w.LastDay = j.ValidUntil.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	// 只读取原工作所属人员资料和工号。
	dep, err := f.segmentDepartment(s, day)
	if err != nil {
		return w, err
	}
	w.Fields = map[string]string{"name": "", "staffNo": "", "company": j.EmployerKey, "store": fmt.Sprint(s.OrgID), "position": s.PositionKey, "department": dep, "date": w.Entry, "payGroup": s.PayGroup}
	err = f.dayValues(&w, j, day)
	return w, err
}

// dayValues 各项期间只能有一个有效值，不使用上一日缺省值。
func (f *rosterFacts) dayValues(w *per.DailyWork, j *ent.HcmPerEmployment, day string) error {
	// 在职只取查询日，离职仅取最后工作日，均已裁剪至次日。
	parts, err := f.relationPeriods(j, orgfacts.Period{From: day, Until: w.Until})
	if err != nil || len(parts) != 1 {
		return roles.ErrConflict
	}
	w.Fields["relation"] = parts[0].value
	if err := f.dailyStatusAt(w, j, day); err != nil {
		return err
	}
	// 已批准的离职安排在末日仍计在职，原试用或正式状态不因待审批单改变。
	if cut, ok := f.exits[j.ID]; ok && day >= cut.From && day <= cut.LastDay {
		w.Fields["status"] = "待离职"
	}
	return nil
}

// dailyStatusAt 试用和正式按独立状态期间判定。
func (f *rosterFacts) dailyStatusAt(w *per.DailyWork, j *ent.HcmPerEmployment, day string) error {
	for _, v := range f.states[j.ID] {
		if atDay(day, rosterSpan(v.ValidFrom, v.ValidUntil)) {
			if w.Fields["status"] != "" {
				return roles.ErrConflict
			}
			w.Fields["status"] = v.ValueKey
			// 计划上界不改变试用状态。
			if v.PlannedUntil != nil {
				w.Fields["probationEnd"] = v.PlannedUntil.AddDate(0, 0, -1).Format(time.DateOnly)
			}
		}
	}
	return rosterDependency(w.Fields["status"] != "")
}

// atDay 左闭右开的业务日判断。
func atDay(day string, p orgfacts.Period) bool {
	return day >= p.From && (p.Until == "" || day < p.Until)
}

// dailyPeople 正式工号稍后由 ProjectStored 按工作用途核定。
func (f *rosterFacts) dailyPeople() error {
	var ids []int64
	for _, j := range f.jobs {
		ids = append(ids, j.PersonID)
	}
	return f.workPeople(f.access.q.Tenant, ids)
}

// segmentDepartment 优先使用已核准岗位段的部门，旧段再按当日组织路径回查。
func (f *rosterFacts) segmentDepartment(s *ent.HcmPerSegment, day string) (string, error) {
	if id := segmentDepartmentID(s); id != "" {
		return id, nil
	}
	return f.department(uint32(s.OrgID), day)
}

// segmentDepartmentID 两种名册优先使用核准任职段上的部门。
func segmentDepartmentID(s *ent.HcmPerSegment) string {
	if s.DepartmentID != nil && *s.DepartmentID > 0 {
		return fmt.Sprint(*s.DepartmentID)
	}
	return ""
}
