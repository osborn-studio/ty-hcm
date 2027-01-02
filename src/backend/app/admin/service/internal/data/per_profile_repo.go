// 在企业锁内批量重算本人根和别名的在职工作，时区依据每份工作原账套。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	book "go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	work "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	exit "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProfileWorkQuery 只能由服务端已核根构造，返回的内部工作清单禁止直接投影。
type ProfileWorkQuery struct {
	Tenant int64     // 企业
	Person int64     // 当前根
	At     time.Time // 真实办理时刻
}

// LockProfileWorks 从全部雇佣和未关闭截止重算，不依据当前页面可见范围删减。
func LockProfileWorks(ctx context.Context, tx *ent.Tx, q ProfileWorkQuery) ([]ProfileUse, error) {
	jobs, err := q.lockJobs(ctx, tx)
	if err != nil || len(jobs) == 0 {
		return nil, err
	}
	return q.loadCutoffs(ctx, tx, jobs)
}

// lockJobs 锁住本人和已核别名名下的全部雇佣，含已经结束的。
func (q ProfileWorkQuery) lockJobs(ctx context.Context, tx *ent.Tx) ([]*ent.HcmPerEmployment, error) {
	if tx == nil || q.Tenant <= 0 || q.Person <= 0 || q.At.IsZero() {
		return nil, roles.ErrInvalid
	}
	roots, err := q.roots(ctx, tx)
	if err != nil {
		return nil, err
	}
	return tx.HcmPerEmployment.Query().Where(work.TenantID(q.Tenant), work.PersonIDIn(roots...)).
		Order(ent.Asc(work.FieldID)).ForUpdate().All(ctx)
}

// loadCutoffs 先锁人员和全组工作，再核实际账套与有效截止。
func (q ProfileWorkQuery) loadCutoffs(ctx context.Context, tx *ent.Tx, jobs []*ent.HcmPerEmployment) ([]ProfileUse, error) {
	zones, err := q.zones(ctx, tx, jobs)
	if err != nil {
		return nil, err
	}
	cuts, err := q.cutoffs(ctx, tx, jobs)
	if err != nil {
		return nil, err
	}
	return q.active(jobs, zones, cuts)
}

// roots 仅接受已核准的直接别名关系。
func (q ProfileWorkQuery) roots(ctx context.Context, tx *ent.Tx) ([]int64, error) {
	rows, err := tx.HcmPerPerson.Query().Where(person.TenantID(q.Tenant), person.Or(person.ID(q.Person), person.CanonicalID(q.Person))).
		Order(ent.Asc(person.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	return q.rootIDs(rows)
}

// rootIDs 校验当前根与每一条别名状态，拒绝失效人员。
func (q ProfileWorkQuery) rootIDs(rows []*ent.HcmPerPerson) ([]int64, error) {
	ids := make([]int64, 0, len(rows))
	found := false
	for _, r := range rows {
		if r.ID == q.Person {
			found = r.State == "ACTIVE" && r.CanonicalID == nil
		} else if r.State != "MERGED" {
			return nil, roles.ErrConflict
		}
		ids = append(ids, r.ID)
	}
	// 缺少生效根时禁止把全部工作视为已离职。
	if !found {
		return nil, roles.ErrConflict
	}
	return ids, nil
}

// zones 缺账套或非法时区必须停止，不能默认使用系统时区。
func (q ProfileWorkQuery) zones(ctx context.Context, tx *ent.Tx, jobs []*ent.HcmPerEmployment) (map[int64]string, error) {
	ids := make([]int64, 0, len(jobs))
	for _, j := range jobs {
		ids = append(ids, j.OriginBookID)
	}
	rows, err := tx.HcmBook.Query().Where(book.TenantID(q.Tenant), book.IDIn(ids...)).Order(ent.Asc(book.FieldID)).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	zones := map[int64]string{}
	for _, b := range rows {
		zones[b.ID] = b.TimeZone
	}
	return zones, nil
}

// cutoffs 截止取核准的最后工作日，与后台是否已经收权无关。
func (q ProfileWorkQuery) cutoffs(ctx context.Context, tx *ent.Tx, jobs []*ent.HcmPerEmployment) (map[int64]*ent.HcmPerExitCurrent, error) {
	ids := make([]int64, 0, len(jobs))
	for _, j := range jobs {
		ids = append(ids, j.ID)
	}
	rows, err := tx.HcmPerExitCurrent.Query().Where(exit.TenantID(q.Tenant), exit.EmploymentIDIn(ids...), exit.ClosedAtIsNil()).
		Order(ent.Asc(exit.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	// 不允许同一工作出现两个未关闭截止。
	cuts := map[int64]*ent.HcmPerExitCurrent{}
	for _, r := range rows {
		if cuts[r.EmploymentID] != nil || r.State != "PENDING" && r.State != "CONFIRMED" {
			return nil, roles.ErrConflict
		}
		cuts[r.EmploymentID] = r
	}
	return cuts, nil
}

// active 按公司账套的半开期间筛选在职集合，保持工作标识排序。
func (q ProfileWorkQuery) active(jobs []*ent.HcmPerEmployment, zones map[int64]string, cuts map[int64]*ent.HcmPerExitCurrent) ([]ProfileUse, error) {
	active := make([]ProfileUse, 0, len(jobs))
	for _, j := range jobs {
		zone := zones[j.OriginBookID]
		start, err := orgclock.Start(j.ValidFrom.Format(time.DateOnly), zone)
		if err != nil {
			return nil, err
		}
		until, err := profileUntil(j, cuts[j.ID], zone)
		if err != nil {
			return nil, err
		}
		// 未入职或已过截止的工作不得获取现值。
		if q.At.Before(start) || until != nil && !q.At.Before(*until) {
			continue
		}
		active = append(active, ProfileUse{Work: j.ID, Book: j.OriginBookID, Company: j.EmployerKey, Until: until})
	}
	return active, nil
}

// profileUntil 取已结束期间与批准截止的最早次日零点。
func profileUntil(j *ent.HcmPerEmployment, cut *ent.HcmPerExitCurrent, zone string) (*time.Time, error) {
	day := ""
	if j.ValidUntil != nil {
		day = j.ValidUntil.Format(time.DateOnly)
	}
	if cut != nil { // 先排除跨账套的错误截止。
		if cut.BookID != j.OriginBookID || cut.State == "CONFIRMED" && !confirmedProfileExit(j, cut) {
			return nil, roles.ErrConflict
		}
		next := cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly)
		if day == "" || next < day {
			day = next
		}
	}
	if day == "" {
		return nil, nil
	}
	t, err := orgclock.Start(day, zone)
	return &t, err
}

// confirmedProfileExit 确认后当前安排仍保留，实停凭据和工作终止日必须与最新安排一致。
func confirmedProfileExit(job *ent.HcmPerEmployment, cut *ent.HcmPerExitCurrent) bool {
	return cut.CutAt != nil && cut.CutKey != nil && *cut.CutKey != "" && job.ExitRef != nil && *job.ExitRef != "" &&
		job.ValidUntil != nil && job.ValidUntil.Equal(cut.LastDay.AddDate(0, 0, 1))
}

// EntryDraftSource 判断需核对在职范围的本人稿，以及原稿是否来自共用档。
func EntryDraftSource(d *ent.HcmPerDocket) (bool, bool) {
	if d.Kind != "ENTRY" || d.FillMode != "SELF" || d.Stage != "VERIFY" && d.Stage != "RETURNED" && d.Stage != "FILL" {
		return false, false
	}
	f, err := decodeForm(d)
	if err != nil {
		return false, false
	}
	if f.NeedsRetake() {
		return true, true
	}
	// 独立稿已交回而原工作恢复时，必须再确认共用现值。
	return d.PersonID != nil && f.Content.Truth != 0 && f.Content.independentValues() == nil, false
}

// ProfileActivity 按已核实根汇总有效工作，不存在的人员不能推断为在职或离职。
func (q ProfileWorkQuery) ProfileActivity(ctx context.Context, tx *ent.Tx, keys []string) (map[string]bool, error) {
	roots, err := tx.HcmPerPerson.Query().Where(person.TenantID(q.Tenant), person.PersonKeyIn(keys...), person.State("ACTIVE"), person.CanonicalIDIsNil()).Select(person.FieldID, person.FieldPersonKey).All(ctx)
	if err != nil || len(roots) == 0 {
		return nil, err
	}
	ids := make([]int64, 0, len(roots))
	for _, r := range roots {
		ids = append(ids, r.ID)
	}
	// 已合并旧档的任职同样参与，避免误判最后一份工作。
	live, err := q.liveRoots(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, r := range roots {
		out[r.PersonKey] = live[r.ID]
	}
	return out, nil
}

// liveRoots 本次统一批量装载根及已并档案的工作，沿用实际账套截止算法。
func (q ProfileWorkQuery) liveRoots(ctx context.Context, tx *ent.Tx, ids []int64) (map[int64]bool, error) {
	aliases, err := tx.HcmPerPerson.Query().Where(person.TenantID(q.Tenant), person.CanonicalIDIn(ids...), person.State("MERGED")).All(ctx)
	if err != nil {
		return nil, err
	}
	roots := map[int64]int64{}
	for _, r := range aliases {
		roots[r.ID] = *r.CanonicalID
		ids = append(ids, r.ID)
	}
	// 与本人办理共用工作、时区和截止依据。
	jobs, err := tx.HcmPerEmployment.Query().Where(work.TenantID(q.Tenant), work.PersonIDIn(ids...)).All(ctx)
	if err != nil || len(jobs) == 0 {
		return nil, err
	}
	uses, err := q.loadCutoffs(ctx, tx, jobs)
	if err != nil {
		return nil, err
	}
	return employedRoots(jobs, roots, uses), nil
}

// employedRoots 从已按时区及截止日筛过的工作还原人员根，不暴露其他工作信息。
func employedRoots(jobs []*ent.HcmPerEmployment, roots map[int64]int64, uses []ProfileUse) map[int64]bool {
	byJob := map[int64]int64{}
	for _, j := range jobs {
		root := j.PersonID
		if id := roots[root]; id != 0 {
			root = id
		}
		byJob[j.ID] = root
	}
	live := map[int64]bool{}
	for _, v := range uses {
		live[byJob[v.Work]] = true
	}
	return live
}
