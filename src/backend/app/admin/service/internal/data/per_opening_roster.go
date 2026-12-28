// 名单采用前按本代候选批量复验无图旧档的核对依据。
package data

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	emp "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"reflect"
	"slices"
	"time"
)

// openingRosters 按旧档编号保存采用事务重算的核证内容。
type openingRosters map[int64]nameRosterView

// matches 仅核对本次仍存在的原始事实，补证引用由已封存的决定持有。
func (live openingRosters) matches(row *ent.HcmPerEvidence) bool {
	var saved nameSeal
	if json.Unmarshal(row.Basis, &saved) != nil {
		return false
	}
	if saved.Roster == nil {
		return true
	}
	current, ok := live[saved.Candidate]
	current.Supplement = saved.Roster.Supplement
	return ok && reflect.DeepEqual(*saved.Roster, current)
}

// openingArchiveBatch 当前工作和证件标记按企业一次读取。
type openingArchiveBatch struct {
	markers []*ent.HcmPerIdentifier // 同一证件类别的有效标记
	jobs    []*ent.HcmPerEmployment // 候选组获准查看的历史工作
}

// liveRosters 有无件候选时才核实双方照片和逐人名册。
func (c OpeningNameCall) liveRosters(work openingNameWork, q CandidateQuery) (openingRosters, error) {
	people, jobs := work.rosterIDs()
	if len(people) == 0 {
		return nil, nil
	}
	// 本人密封原单和缺件状态由整组共用。
	sheet, err := rosterSheet(c.Context, c.Tx, c.Docket)
	if err != nil {
		return nil, err
	}
	state, err := rosterSubjectPhoto(c.Context, c.Tx, c.Docket)
	if err != nil {
		return nil, err
	}
	batch, err := c.archiveBatch(q, people, jobs)
	if err != nil {
		return nil, err
	}
	view := nameRosterView{Docket: nameFact{c.Docket.ID, c.Docket.Version}, Sheet: sheet.ID, SheetVersion: sheet.Version, State: state}
	return batch.rosters(work, q, view)
}

// rosterIDs 只加载缺图候选本人、归根人和实际经历。
func (work openingNameWork) rosterIDs() ([]int64, []int64) {
	var people, jobs []int64
	for _, r := range work.set.Rows {
		if r.Photo != "AVAILABLE" {
			people = append(people, r.ID, r.Root)
			jobs = append(jobs, historyIDs(r)...)
		}
	}
	return people, jobs
}

// archiveBatch 与核看时使用相同的证件类别、有效期、工作起日及稳定顺序。
func (c OpeningNameCall) archiveBatch(q CandidateQuery, people, jobs []int64) (openingArchiveBatch, error) {
	var b openingArchiveBatch
	var err error
	b.markers, err = c.Tx.HcmPerIdentifier.Query().Where(id.TenantID(q.Tenant), id.PersonIDIn(people...), id.Kind("VERIFIED"), id.Namespace(q.Document),
		id.ReplacedByIsNil()).Select(id.FieldID, id.FieldPersonID, id.FieldVersion, id.FieldValueKey, id.FieldProofRef,
		id.FieldOriginBookID, id.FieldValidFrom, id.FieldValidUntil).Order(id.ByID()).All(c.Context)
	if err != nil {
		return b, err
	}
	// 工号必须来自已生效的实际雇佣。
	b.jobs, err = c.Tx.HcmPerEmployment.Query().Where(emp.TenantID(q.Tenant), emp.PersonIDIn(people...), emp.IDIn(jobs...), emp.EmploymentNoNEQ("")).
		Select(emp.FieldID, emp.FieldPersonID, emp.FieldVersion, emp.FieldEmploymentNo, emp.FieldValidFrom, emp.FieldValidUntil, emp.FieldOriginBookID).Order(emp.ByID()).All(c.Context)
	if err != nil {
		return b, err
	}
	return c.datedArchive(q.Tenant, b)
}

// datedArchive 批量读取标记与工作各自的时区，避免数据库会话时区干扰日期列。
func (c OpeningNameCall) datedArchive(tenant int64, b openingArchiveBatch) (openingArchiveBatch, error) {
	books := make([]int64, 0, len(b.markers)+len(b.jobs))
	for _, m := range b.markers {
		books = append(books, m.OriginBookID)
	}
	// 同一人可有多份不同账套的工作。
	for _, j := range b.jobs {
		books = append(books, j.OriginBookID)
	}
	q := OpeningFactQuery{Tenant: tenant, At: c.At}
	days, err := q.bookDays(c.Context, c.Tx, books)
	if err != nil {
		return openingArchiveBatch{}, err
	}
	return b.onDay(days)
}

// onDay 标记只取当天有效的，工作保留已经结束的经历。日期筛选列不加入原凭据摘要。
func (b openingArchiveBatch) onDay(days openingDays) (openingArchiveBatch, error) {
	var out openingArchiveBatch
	for _, m := range b.markers {
		active, err := days.current(m.OriginBookID, m.ValidFrom, m.ValidUntil)
		if err != nil {
			return out, err
		}
		// 还原原有凭据列，防止仅因筛选列增加而改变摘要。
		if active {
			m.OriginBookID, m.ValidFrom, m.ValidUntil = 0, time.Time{}, nil
			out.markers = append(out.markers, m)
		}
	}
	return out.startedJobs(days, b.jobs)
}

// startedJobs 工作只看起日，授权交集仍由原经历范围裁剪。
func (out openingArchiveBatch) startedJobs(days openingDays, jobs []*ent.HcmPerEmployment) (openingArchiveBatch, error) {
	for _, j := range jobs {
		started, err := days.current(j.OriginBookID, j.ValidFrom, nil)
		if err != nil {
			return out, err
		}
		// 工作所属账套只用于日界换算。
		if started {
			j.OriginBookID = 0
			out.jobs = append(out.jobs, j)
		}
	}
	return out, nil
}

// rosters 复用原核证摘要，人员和根号都不能借用他人的有效标记。
func (b openingArchiveBatch) rosters(w openingNameWork, q CandidateQuery, v nameRosterView) (openingRosters, error) {
	out := openingRosters{}
	group := NamePhotoGroup{Set: w.set, Query: q}
	for _, r := range w.set.Rows {
		if r.Photo == "AVAILABLE" {
			continue
		}
		proof, err := b.rosterProof(w.copies, group, r)
		if err != nil {
			return nil, err
		}
		// 仅比较已封存的核证依据，不把工作明文载入凭据。
		proof.history = nil
		v.CandidateState, v.Proof = r.Photo, proof
		out[r.ID] = v
	}
	return out, nil
}

// rosterProof 每份证明都必须对应当前候选已批准的原单。
func (b openingArchiveBatch) rosterProof(copies *nameCopyBatch, group NamePhotoGroup, r perstore.Candidate) (NamePhotoProof, error) {
	doc := copies.applied[r.ID]
	if doc == nil {
		return NamePhotoProof{}, roles.ErrConflict
	}
	// 逐项核对原已批准的名册来源、实际比对和授权区间。
	in := b.project(r)
	in.doc, in.opening = doc, copies.openings[doc.ID]
	return group.sealArchive(in)
}

// project 分组用的人员号不参与原核证摘要，投影回原核证列。
func (b openingArchiveBatch) project(r perstore.Candidate) nameArchiveInput {
	in := nameArchiveInput{periods: r.History, markers: []*ent.HcmPerIdentifier{}, jobs: []*ent.HcmPerEmployment{}}
	for _, marker := range b.markers {
		if marker.PersonID == r.ID || marker.PersonID == r.Root {
			m := *marker
			m.PersonID = 0
			in.markers = append(in.markers, &m)
		}
	}
	// 原经历须同时属于本候选和已授权工作。
	ids := historyIDs(r)
	for _, job := range b.jobs {
		if (job.PersonID == r.ID || job.PersonID == r.Root) && slices.Contains(ids, job.ID) {
			j := *job
			j.PersonID = 0
			in.jobs = append(in.jobs, &j)
		}
	}
	in.jobs = visibleNameJobs(r, in.jobs)
	return in
}
