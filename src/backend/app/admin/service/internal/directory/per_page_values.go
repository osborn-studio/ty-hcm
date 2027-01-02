// 在可见名单内批量读取工作、姓名、岗位和工号，不将授权范围之外的字段送入搜索。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	seg "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	use "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"google.golang.org/protobuf/proto"
	"strings"
	"time"
)

// pageValues 在同一事务内固定权限和可见结果，不保存跨请求缓存。
func (x *workSession) pageValues(rows []*pageTicket) error {
	if len(rows) == 0 {
		return nil
	}
	jobs, people := pageSubjects(rows)
	// 正式档案和待入职原单使用各自的权威来源。
	if err := x.pagePeople(rows, people); err != nil {
		return err
	}
	// 改期单的姓名沿用原入职单的可见范围。
	if err := x.dateNames(rows); err != nil {
		return err
	}
	if err := x.pageOffers(rows); err != nil {
		return err
	}
	if err := x.pageJobs(rows); err != nil {
		return err
	}
	if err := x.pageNumbers(rows, jobs); err != nil {
		return err
	}
	return x.pageNames(rows)
}

// deskValues 待办摘要只要门店名称，姓名、工号和加密内容在查询里就不读。
func (x *workSession) deskValues(rows []*pageTicket) error {
	if x.brief {
		return x.pageNames(rows)
	}
	return x.pageValues(rows)
}

// pageSubjects 先收集可见的工作以及具有姓名权限的人员。
func pageSubjects(rows []*pageTicket) (jobs, people []int64) {
	for _, p := range rows {
		if p.doc.PersonID != nil && p.read("name") {
			people = append(people, *p.doc.PersonID)
		}
		if p.doc.EmploymentID != nil {
			jobs = append(jobs, *p.doc.EmploymentID)
		}
	}
	return jobs, people
}

// pagePeople 正式档案仅使用本企业当前可见的显示名。
func (x *workSession) pagePeople(rows []*pageTicket, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	var roots []string
	for _, p := range rows {
		if p.doc.PersonID != nil && p.read("name") {
			roots = append(roots, p.t.partyRoot(p.doc.SubjectKey))
		}
	}
	// 统一加载已获权的档案与归并根。
	people, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(int64(x.Actor.TenantID)), person.Or(person.IDIn(ids...), person.PersonKeyIn(roots...))).Select(person.FieldID, person.FieldPersonKey, person.FieldDisplayName).All(x.ctx)
	if err != nil {
		return err
	}
	x.applyPeople(rows, people)
	return nil
}

// applyPeople 原工作保留历史归属，列表姓名按已经核准的归根人显示。
func (x *workSession) applyPeople(rows []*pageTicket, people []*ent.HcmPerPerson) {
	byKey := map[string]string{}
	names := map[int64]string{}
	for _, v := range people {
		names[v.ID] = v.DisplayName
		byKey[v.PersonKey] = v.DisplayName
	}
	// 逐行匹配当前员工，缺少档案的登记另走发单姓名。
	for _, p := range rows {
		if p.doc.PersonID == nil || !p.read("name") {
			continue
		}
		v := names[*p.doc.PersonID]
		if alias := p.t.aliases[p.doc.SubjectKey]; alias != "" {
			v = byKey[alias]
		}
		if v != "" {
			p.row.EmployeeName = proto.String(v)
		}
	}
}

// pageOffers 对未建档的当前入职单批量核对密文并解封授权字段。
func (x *workSession) pageOffers(rows []*pageTicket) error {
	var queries []*data.PageRead
	byCase := map[int64]*pageTicket{}
	for _, p := range rows {
		if p.doc.Kind != "ENTRY" {
			continue
		}
		q := &data.PageRead{Doc: p.doc, Stage: p.facts.Stage, Name: p.row.EmployeeName == nil && p.read("name"), Offer: p.read("position") || p.read("relation")}
		p.entryQuestions(q)
		queries = append(queries, q)
		byCase[p.doc.CaseID] = p
	}
	// 退回说明的保留用途须按当前企业核实。
	if err := x.listStore().PageEntries(x.ctx, x.Tx, queries); err != nil {
		return err
	}
	for _, q := range queries {
		byCase[q.Doc.CaseID].applyOffer(q)
	}
	return x.entryNotices(byCase)
}

// listStore 列表副本绑定本次登录身份，留存期限与列表其他内容取同一业务时点。
func (x *workSession) listStore() data.SecretRepo {
	store := x.profileStore
	store.Session = x.Actor
	store.Uses = store.Uses.At(x.Now)
	return store
}

// applyOffer 只填充获准显示的字段。
func (p *pageTicket) applyOffer(q *data.PageRead) {
	p.appendQuestions(q)
	if q.Employee != "" {
		p.row.EmployeeName = proto.String(q.Employee)
	}
	if p.read("position") {
		p.keys.Position = q.Position
	}
	if p.read("relation") {
		p.keys.Relation = q.Relation
	}
}

// pageJobs 使用业务日或变动前最后一段有效主岗，不能借用其他店或另一份工作。
func (x *workSession) pageJobs(rows []*pageTicket) error {
	jobs, stores := pagePositionKeys(rows)
	if len(jobs) == 0 {
		return nil
	}
	parts, err := x.Tx.HcmPerSegment.Query().Where(seg.TenantID(int64(x.Actor.TenantID)), seg.EmploymentIDIn(jobs...),
		seg.OrgIDIn(stores...), seg.Kind("PRIMARY"), seg.ReplacedByIsNil()).Order(ent.Desc(seg.FieldValidFrom, seg.FieldID)).
		Select(seg.FieldEmploymentID, seg.FieldOrgID, seg.FieldPositionKey, seg.FieldValidFrom, seg.FieldValidUntil).All(x.ctx)
	if err != nil {
		return err
	}
	assignPagePositions(rows, parts)
	return nil
}

// pagePositionKeys 入职安排已给出岗位或无权查看时，不加载该工作名下的历史任职段。
func pagePositionKeys(rows []*pageTicket) ([]int64, []int64) {
	var jobs, stores []int64
	seen := map[int64]bool{}
	for _, p := range rows {
		if p.doc.EmploymentID == nil || !p.home || !p.read("position") || p.keys.Position != "" {
			continue
		}
		jobs = append(jobs, *p.doc.EmploymentID)
		// 同店多份工作共用一个门店筛选条件。
		if !seen[p.doc.OrgID] {
			stores = append(stores, p.doc.OrgID)
			seen[p.doc.OrgID] = true
		}
	}
	return jobs, stores
}

// assignPagePositions 批次可能含同一工作的多个原店，每单仍核对原店、日期和字段权限。
func assignPagePositions(rows []*pageTicket, parts []*ent.HcmPerSegment) {
	byJob := map[int64][]*ent.HcmPerSegment{}
	for _, s := range parts {
		byJob[s.EmploymentID] = append(byJob[s.EmploymentID], s)
	}
	for _, p := range rows {
		// 原店岗位按业务日取值。
		if !p.home || !p.read("position") || p.keys.Position != "" {
			continue
		}
		for _, s := range byJob[valueOf(p.doc.EmploymentID)] {
			if p.atStore(s) {
				p.keys.Position = s.PositionKey
				break
			}
		}
	}
}

// atStore 生效首日保留原店最后一段，离职末日仍归原店。
func (p *pageTicket) atStore(s *ent.HcmPerSegment) bool {
	day := p.row.EffectiveOn
	return p.doc.OrgID == s.OrgID && s.ValidFrom.Format(time.DateOnly) <= day && (s.ValidUntil == nil || s.ValidUntil.Format(time.DateOnly) >= day)
}

// pageNumbers 只用这份工作的工号用途，保留前导零。
func (x *workSession) pageNumbers(rows []*pageTicket, jobs []int64) error {
	if len(jobs) == 0 {
		return nil
	}
	uses, err := x.Tx.HcmPerStaffUse.Query().Where(use.TenantID(int64(x.Actor.TenantID)), use.EmploymentIDIn(jobs...), use.Role("WORK"), use.ReplacedByIsNil()).Order(ent.Asc(use.FieldValidFrom)).All(x.ctx)
	if err != nil {
		return err
	}
	// 工号归属只从当前工作用途反查。
	ids := make([]int64, 0, len(uses))
	for _, v := range uses {
		ids = append(ids, valueOf(v.IdentifierID))
	}
	records, err := x.Tx.HcmPerIdentifier.Query().Where(id.TenantID(int64(x.Actor.TenantID)), id.IDIn(ids...), id.Kind("STAFF")).All(x.ctx)
	if err != nil {
		return err
	}
	assignPageNumbers(rows, uses, records)
	return nil
}

// assignPageNumbers 同一人多份工作分开计算。
func assignPageNumbers(rows []*pageTicket, uses []*ent.HcmPerStaffUse, records []*ent.HcmPerIdentifier) {
	numbers := map[int64]*ent.HcmPerIdentifier{}
	for _, v := range records {
		numbers[v.ID] = v
	}
	byJob := map[int64][]*ent.HcmPerStaffUse{}
	for _, v := range uses {
		byJob[valueOf(v.EmploymentID)] = append(byJob[valueOf(v.EmploymentID)], v)
	}
	for _, p := range rows {
		p.staffNumber(byJob[valueOf(p.doc.EmploymentID)], numbers)
	}
}

// staffNumber 仅对同公司、同工作、业务日仍有权使用的工号投影。
func (p *pageTicket) staffNumber(uses []*ent.HcmPerStaffUse, numbers map[int64]*ent.HcmPerIdentifier) {
	if !p.read("staffNo") {
		return
	}
	day := p.row.EffectiveOn
	for _, u := range uses {
		if u.CompanyKey != p.doc.CompanyKey || u.ValidFrom.Format(time.DateOnly) > day || u.ValidUntil != nil && u.ValidUntil.Format(time.DateOnly) <= day {
			continue
		}
		if n := numbers[valueOf(u.IdentifierID)]; n != nil && n.Namespace == u.CompanyKey {
			p.row.StaffNo = proto.String(n.ValueKey)
		}
	}
}

// pageNames 门店、岗位、用工类型都调用统一目录服务。
func (x *workSession) pageNames(rows []*pageTicket) error {
	batch := data.NameBatch{Tenant: x.Actor.TenantID, Book: x.Actor.BookID, Day: x.Now}
	for _, p := range rows {
		batch.Rows = append(batch.Rows, p.keys, p.target)
	}
	names, err := data.LoadPersonnelNames(x.ctx, x.Tx.Client(), batch)
	if err != nil {
		return err
	}
	for i, p := range rows {
		p.labels(names[2*i], names[2*i+1])
	}
	return nil
}

// labels 另一侧没有范围时连箭头和占位符也不返回。
func (p *pageTicket) labels(home, other data.NameKeys) {
	r := p.row
	if p.keys.Store != "" {
		r.StoreName = proto.String(home.Store)
		if p.keys.Company != "" {
			p.exitScope = &api.ExitScope{Company: p.keys.Company, CompanyName: home.Company, Store: p.keys.Store, StoreName: home.Store}
		}
	}
	if p.keys.Position != "" {
		r.PositionName = proto.String(home.Position)
	}
	if p.keys.Relation != "" {
		r.RelationName = proto.String(home.Relation)
	}
	// 接收侧单独投影。
	if p.target.Store != "" {
		r.OtherStoreName = proto.String(other.Store)
	}
	if p.target.Position != "" {
		r.OtherPositionName = proto.String(other.Position)
	}
	r.Content = proto.String(p.description())
}

// description 只使用已投影的非敏感字段，调薪不携带金额。
func (p *pageTicket) description() string {
	r := p.row
	home := p.moveStores()
	switch p.doc.Kind {
	case "ENTRY":
		return strings.TrimSpace(home + " " + r.EffectiveOn + " 入职")
	case "EXIT":
		return "最后工作日 " + r.EffectiveOn
		// 异动按事项标注变化内容。
	case "MOVE":
		if r.GetMoveType() == "转正" {
			return "试用期 → 正式"
		}
		detail := strings.TrimSpace(r.GetMoveType() + " " + home)
		if p.t.body.Term.Last != "" {
			detail += fmt.Sprintf("，至 %s", p.t.body.Term.Last)
		}
		return detail
	}
	return p.item.Title
}

// matches 只允许当前完整姓名和实际工号，不支持部分匹配。
func (p *pageTicket) matches(keyword string, staff bool) bool {
	return keyword == "" || keyword == p.row.GetEmployeeName() || staff && keyword == p.row.GetStaffNo()
}

// moveStores 两侧都可见时才显示变更箭头。
func (p *pageTicket) moveStores() string {
	r := p.row

	home := strings.TrimSpace(r.GetStoreName() + " " + r.GetPositionName())
	other := strings.TrimSpace(r.GetOtherStoreName() + " " + r.GetOtherPositionName())
	if home != "" && other != "" {
		home += " → "
	}
	return home + other
}

// dateNames 子单须匹配原入职单、门店及冻结版本，按批读取已授权姓名。
func (x *workSession) dateNames(rows []*pageTicket) error {
	var ids []int64
	for _, p := range rows {
		if p.doc.Kind == "ENTRY_DATE" && p.row.EmployeeName == nil && p.read("name") {
			ids = append(ids, valueOf(p.doc.ParentRevisionID))
		}
	}
	if len(ids) == 0 {
		return nil
	}
	docs, err := x.Tx.HcmPerDocket.Query().Where(docket.TenantID(int64(x.Actor.TenantID)), docket.BookID(x.Actor.BookID), docket.Kind("ENTRY"), docket.RevisionIDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	return x.applyDateNames(rows, docs)
}

// applyDateNames 仅填同一办理对象，已无可用原件不猜姓名。
func (x *workSession) applyDateNames(rows []*pageTicket, docs []*ent.HcmPerDocket) error {
	var queries []*data.PageRead
	byRevision := map[int64]*data.PageRead{}
	for _, doc := range docs {
		q := &data.PageRead{Doc: doc, Name: true}
		queries = append(queries, q)
		byRevision[doc.RevisionID] = q
	}
	// 用发起查询的账号核验姓名读取范围。
	if err := x.listStore().PageEntries(x.ctx, x.Tx, queries); err != nil {
		return err
	}
	for _, p := range rows {
		d := p.doc
		q := byRevision[valueOf(d.ParentRevisionID)]
		if d.Kind == "ENTRY_DATE" && q != nil && q.Doc.CaseID == d.RootCaseID && q.Doc.OrgID == d.OrgID && q.Doc.CompanyKey == d.CompanyKey && p.read("name") && p.row.EmployeeName == nil {
			p.row.EmployeeName = compareText(q.Employee)
		}
	}
	return nil
}
