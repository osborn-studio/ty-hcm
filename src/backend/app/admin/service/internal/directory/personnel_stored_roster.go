// 受控日名册从同一事务按实际段装入工作身份和主号，任何名单副本中的姓名、工号或电话都不能替代原件。
package directory

import (
	"context"
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProjectStored 只接收当前授权查询取得的实际段和实际人员单。先补齐归属，再按 0012 裁剪。
func (b RosterBasis) ProjectStored(ctx context.Context, db *ent.Client, rows []DailyAssignment) (RosterBasis, error) {
	if db == nil || len(rows) == 0 || b.Watermark == "" {
		return RosterBasis{}, roles.ErrForbidden
	}
	next, pending, err := splitRoster(rows)
	if err != nil {
		return RosterBasis{}, err
	}
	b.phoneOwners = map[string]phoneOwner{}
	marks, err := b.formalMarks(ctx, db, next)
	if err != nil {
		return RosterBasis{}, err
	}
	// 原单与实际段可同号，两类资格独立重验后才按人合并。
	if len(pending) > 0 {
		if err = projectPending(ctx, db, pending, marks); err != nil {
			return RosterBasis{}, err
		}
	}
	return b.projectNumbers(ctx, db, append(next, pending...), marks)
}

// splitRoster 不用雇佣表查找尚未到岗的人员单。切分前核同次选账和授权身份。
func splitRoster(rows []DailyAssignment) ([]DailyAssignment, []DailyAssignment, error) {
	var next, pending []DailyAssignment
	for _, r := range rows {
		if !r.sameRead(rows[0].Request) || r.Work.ID <= 0 {
			return nil, nil, roles.ErrForbidden
		}
		if r.Work.Kind == "ENTRY" {
			pending = append(pending, r)
		} else {
			next = append(next, r)
		}
	}
	return next, pending, nil
}

// formalMarks 当前实际段与同一份工作的号码归属同时装入，查询结果不得跨人。
func (b RosterBasis) formalMarks(ctx context.Context, db *ent.Client, next []DailyAssignment) (map[string]string, error) {
	marks := map[string]string{}
	if len(next) == 0 {
		return marks, nil
	}
	segs, jobs, err := storedSegments(ctx, db, next[0].Request.Tenant, next)
	if err != nil {
		return nil, err
	}
	// 按同一段和工作校对来源后再投影，不得借原人员的权限读保留人。
	for ix := range next {
		r := &next[ix]
		seg := segs[r.Work.ID]
		if seg == nil || !r.stored(seg, jobs[seg.EmploymentID]) {
			return nil, roles.ErrConflict
		}
		// 授权重读后换人、换号或段版变化都使旧页失效。
		w := jobs[seg.EmploymentID]
		b.phoneOwners[dailyIdentity(r.Work)] = phoneOwner{person: w.root.ID, job: w.job.ID, org: seg.OrgID, company: w.job.EmployerKey}
		marks[dailyIdentity(r.Work)] = orgDigest(seg.ID, seg.Version, w.job.Version, w.root.Version, w.main, w.aliases)
	}
	return marks, nil
}

// projectNumbers 只把实际可见工作关联到快照，无权工作变动不应使本次翻页失效。
func (b RosterBasis) projectNumbers(ctx context.Context, db *ent.Client, rows []DailyAssignment, marks map[string]string) (RosterBasis, error) {
	if err := alignRosterActor(ctx, db, rows); err != nil {
		return RosterBasis{}, err
	}
	out, err := b.Project(ctx, db, rows)
	if err != nil {
		return RosterBasis{}, err
	}
	visible := make([]string, len(out.Works))
	for k, w := range out.Works {
		visible[k] = marks[dailyIdentity(w)]
	}
	slices.Sort(visible)
	out.Watermark = orgDigest(b.Watermark, visible)
	return out, nil
}

// alignRosterActor 全部工作必须来自同次经办，再用现时根进行本人回避。
func alignRosterActor(ctx context.Context, db *ent.Client, rows []DailyAssignment) error {
	q := rows[0].Request
	actor, err := rosterActor(ctx, db, q.Tenant, q.Actor)
	if err != nil {
		return err
	}
	for k := range rows {
		if rows[k].Request.Actor != q.Actor {
			return roles.ErrForbidden
		}
		rows[k].Request.Actor = actor
	}
	return nil
}

// actorRow 只读取本人回避所需的原登录键、归并标记和账套，不加载个人资料。
func actorRow(db *ent.Client, tenant int64, filter predicate.HcmPerPerson) *ent.HcmPerPersonSelect {
	return db.HcmPerPerson.Query().Where(p.TenantID(tenant), filter).
		Select(p.FieldID, p.FieldPersonKey, p.FieldOriginBookID, p.FieldState, p.FieldCanonicalID)
}

// rosterActor 经办人未建正式档案时沿用绑定键，合并后采用同一企业核准的现时根。
func rosterActor(ctx context.Context, db *ent.Client, tenant int64, actor string) (string, error) {
	row, err := actorRow(db, tenant, p.PersonKey(actor)).Only(ctx)
	if ent.IsNotFound(err) && actor != "" {
		return actor, nil
	}
	if err != nil {
		return "", roles.ErrForbidden
	}
	if row.State == "ACTIVE" && row.CanonicalID == nil {
		return row.PersonKey, nil
	}
	// 只认直接生效的保留人，不能用第三人承接未核清的归并。
	if row.CanonicalID == nil {
		return "", roles.ErrForbidden
	}
	root, err := actorRow(db, tenant, p.And(p.ID(*row.CanonicalID), p.State("ACTIVE"), p.CanonicalIDIsNil())).Only(ctx)
	if err != nil || !sameWorkRoot(row, root) || root.PersonKey == "" {
		return "", roles.ErrForbidden
	}
	return root.PersonKey, nil
}

// storedSegments 按命中实际段批量加载归属，待入职没有实际段，禁止混作在职。
func storedSegments(ctx context.Context, db *ent.Client, tenant int64, rows []DailyAssignment) (map[int64]*ent.HcmPerSegment, map[int64]*workNumbers, error) {
	ids := make([]int64, len(rows))
	for n, r := range rows {
		if r.Work.Kind == "ENTRY" || r.Work.ID <= 0 || r.Request.Tenant != tenant {
			return nil, nil, roles.ErrConflict
		}
		ids[n] = r.Work.ID
	}
	loaded, err := db.HcmPerSegment.Query().Where(s.TenantID(tenant), s.IDIn(ids...), s.ReplacedByIsNil()).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	// 只允许用企业当前的未替代段回查工作。
	byID := map[int64]*ent.HcmPerSegment{}
	jobs := make([]int64, len(loaded))
	for n, seg := range loaded {
		byID[seg.ID] = seg
		jobs[n] = seg.EmploymentID
	}
	index, err := loadWorkNumbers(ctx, db, tenant, jobs)
	return byID, index, err
}

// stored 同一工作各实际段共用其主号。截止未确认不提供在职或已离职行。
func (r *DailyAssignment) stored(seg *ent.HcmPerSegment, w *workNumbers) bool {
	if w == nil || r.Org != seg.OrgID || r.Company != w.job.EmployerKey || seg.Kind != r.Work.Kind || seg.OriginBookID != w.job.OriginBookID {
		return false
	}
	if r.Request.Group != "" && r.Request.Group != seg.PayGroup {
		return false
	}
	line := &r.Work
	line.Root, line.Job, line.Segment = w.root.PersonKey, w.job.EmploymentNo, seg.SegmentNo
	day, ok := w.observation(line, seg, r.Request.Date)
	if !ok {
		return false
	}
	// 勿复用原投影中的字段内容，手机号需待 0025 和 0019 在当前事务按用途核实。
	line.Fields = maps.Clone(line.Fields)
	if line.Fields == nil {
		line.Fields = map[string]string{}
	}
	delete(line.Fields, "phone")
	line.Fields["name"], line.Fields["date"], line.Fields["payGroup"] = w.root.DisplayName, line.Entry, seg.PayGroup
	line.Fields["staffNo"], line.History = w.at(day)
	return line.Fields["staffNo"] != ""
}

// observation 入职日独立保存，人员和实际段必须同时覆盖查询日或末个工作日。
func (w *workNumbers) observation(line *per.DailyWork, seg *ent.HcmPerSegment, day string) (string, bool) {
	j := w.job
	period, work := rosterSpan(seg.ValidFrom, seg.ValidUntil), rosterSpan(j.ValidFrom, j.ValidUntil)
	line.Entry, line.From, line.Until = work.From, period.From, period.Until
	if j.HiredOn != nil {
		line.Entry = j.HiredOn.Format(time.DateOnly)
	}
	line.Confirmed, line.LastDay = false, ""
	// 截止日当天仍按在职办理。
	if j.ValidUntil != nil {
		line.LastDay = j.ValidUntil.AddDate(0, 0, -1).Format(time.DateOnly)
		line.Confirmed = j.ExitRef != nil && *j.ExitRef != ""
		day = min(day, line.LastDay)
	}
	return day, line.Entry <= work.From && work.From <= day && line.From <= day && (line.Until == "" || day < line.Until)
}
