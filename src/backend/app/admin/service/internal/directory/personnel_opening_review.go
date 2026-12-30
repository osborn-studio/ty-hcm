// 核对以受理批和真实原件为准，禁止用新请求替换原组。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// validOpeningDecision 退回必须说明原因，批准不得夹带退回意见。
func (x *openingSession) validOpeningDecision() bool {
	r := x.in.ReturnReason
	return x.in.Decision == "PASS" && r == "" || x.in.Decision == "RETURN" && strings.TrimSpace(r) != "" && utf8.RuneCountInString(r) <= 500
}

// reviewOpening 同一命令重放只回原结果，重新核对不得替换原件。
func (x *openingSession) reviewOpening() (*api.OpeningReply, error) {
	if len(x.in.Content) != 0 || x.in.TemplateKey != "" || !x.validOpeningDecision() {
		return nil, roles.ErrInvalid
	}
	if err := x.openingTarget(); err != nil {
		return nil, err
	}
	old, err := x.openingPrior("PER_REVIEW")
	if err != nil || old != nil {
		return old, err
	}
	if x.group.State != "ACCEPTED" || x.rev.ApprovalState != "PENDING" {
		return nil, roles.ErrConflict
	}
	return x.verifyOpening()
}

// verifyOpening 先重查经办及核对权限，再核对原件和办理凭据。
func (x *openingSession) verifyOpening() (*api.OpeningReply, error) {
	source, err := x.reviewSource()
	if err != nil {
		return nil, err
	}
	evidence, err := x.openingEvidence(source)
	if err != nil {
		return nil, err
	}
	if err = x.applyOpening(evidence); err != nil {
		return nil, err
	}
	// 已记账的退回结果不能作为批准回执。
	if evidence.Verdict == "RETURN" {
		return x.replyOpening("RETURNED"), nil
	}
	return x.replyOpening("APPLIED"), nil
}

// openingTarget 只按当前企业和原账套定位，人和门店都必须能重核。
func (x *openingSession) openingTarget() error {
	id, err := strconv.ParseInt(x.in.GroupId, 10, 64)
	if err != nil {
		return roles.ErrInvalid
	}
	q := x.lookup
	x.group, err = x.Tx.HcmPerGroup.Query().Where(g.ID(id), g.TenantID(q.Tenant), g.BookID(q.Book)).ForUpdate().Only(x.ctx)
	if err != nil || x.group.RevisionID == nil {
		return roles.ErrForbidden
	}
	x.rev, err = x.Tx.HcmRevision.Get(x.ctx, *x.group.RevisionID)
	if err != nil {
		return err
	}
	return x.readOpeningDocket()
}

// readOpeningDocket 未获权时不解密任何正文。
func (x *openingSession) readOpeningDocket() error {
	q := x.lookup
	doc, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.RevisionID(x.rev.ID), d.Kind("REVIEW")).Only(x.ctx)
	if err != nil || json.Unmarshal(doc.Form, &x.frozen) != nil || !x.frozen.covered(x.access.openingStores("enroll_check"), doc.OrgID) {
		return roles.ErrForbidden
	}
	f := x.frozen
	// 与待办采用相同的自然人回避，在解封前拒绝核对本人。
	if !x.independentChecker(f) || f.Facts != x.in.Snapshot || doc.BasisDigest != f.Facts {
		return roles.ErrForbidden
	}
	// 模板取原受理店，岗位和授权均按实际行门店。
	x.lookup.Key, x.lookup.Store = f.Template, fmt.Sprint(doc.OrgID)
	if f.TemplateStore != "" {
		x.lookup.Store = f.TemplateStore
	}
	return nil
}

// reviewSource 受控解封只在本事务内短暂保留，原始经办版本必须一致。
func (x *openingSession) reviewSource() ([]*ent.HcmPerImportLine, error) {
	q, f := x.lookup, x.frozen
	lines, err := x.Tx.HcmPerImportLine.Query().Where(l.TenantID(q.Tenant), l.GroupID(x.group.ID), l.AttemptKey(f.Attempt), l.BookID(q.Book)).Order(ent.Asc(l.FieldRowNo)).All(x.ctx)
	if err != nil || len(lines) == 0 || lines[0].CommandID == nil {
		return nil, roles.ErrConflict
	}
	line := lines[0]
	raw, err := x.vault.OpeningOriginal(x.ctx, x.Tx, x.openingUse(*line.CommandID, line.CompanyKey), f.Ref)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	// 切换权限、政策和原件内容后不得借原决定继续。
	if err = x.prepareOpening(raw); err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(x.frozen, f) || x.unit.Digest != x.group.Digest || x.unit.Key != x.group.GroupKey {
		return nil, roles.ErrConflict
	}
	x.linkParts()
	return lines, nil
}

// openingEvidence 按原受理和当前公司明细重建两侧回执。
func (x *openingSession) openingEvidence(lines []*ent.HcmPerImportLine) (OpeningEvidence, error) {
	q, f := x.lookup, x.frozen
	k := perstore.ImportRef{Tenant: q.Tenant, Book: q.Book, Batch: x.group.BatchID, Group: x.group.ID, Attempt: f.Attempt, Key: x.unit.Key, Digest: x.unit.Digest}
	a := perstore.ImportAttempt{Ref: k, Unit: x.unit, Items: map[int]int64{}}
	receipt := perstore.ImportReceipt{Ref: k, State: "ACCEPTED", Case: x.rev.CaseID, Revision: x.rev.ID}
	if len(lines) != len(x.parts) {
		return OpeningEvidence{}, roles.ErrConflict
	}
	// 每行的回指都必须来自受理时的同一命令。
	for i, line := range lines {
		route := x.unit.Lines[i]
		if line.CommandID == nil || int(line.RowNo) != route.Row || *line.CommandID != *lines[0].CommandID {
			return OpeningEvidence{}, roles.ErrConflict
		}
		x.parts[i].line = line
		a.Items[route.Row] = line.ItemID
		m := perstore.ImportMirror{Attempt: k.Attempt, Command: *line.CommandID, CommandBook: q.Book, CommandCase: x.rev.CaseID, Revision: x.rev.ID, RevisionBook: q.Book, RevisionCase: x.rev.CaseID, Use: "REVIEW"}
		receipt.Lines = append(receipt.Lines, perstore.ImportLink{Ref: k, Item: line.ItemID, Route: route, Mirror: m})
	}
	// 只有姓名无待核候选时可直接创建。
	group, err := x.openingGroup()
	return OpeningEvidence{Attempt: a, Receipt: receipt, Group: group, Verdict: x.in.Decision}, err
}

// openingSetup 汇总本次双人授权与冻结依据。
type openingSetup struct {
	maker, checker per.ActionAuthority // 经办与独立核对授权
	review         perstore.OpeningReview
	basis          perstore.OpeningBasis
}

// openingSetup 重新取得当前双人授权及原组冻结依据，并覆盖全部相关公司。
func (x *openingSession) openingSetup(extra []per.ActionArea) (openingSetup, error) {
	q, f := x.lookup, x.frozen
	maker, err := x.openingMaker(extra)
	if err != nil {
		return openingSetup{}, err
	}
	checker, err := x.openingAuthority("enroll_check", x.checkerActor(), extra)
	if err != nil {
		return openingSetup{}, err
	}
	// 人员和双方权限均在本企业锁内重取，不接受旧结论。
	review := perstore.OpeningReview{Tenant: q.Tenant, Person: f.Subject, Members: []string{f.Subject}, Maker: maker, Checker: checker, Salary: true}
	basis := perstore.OpeningBasis{Group: x.group.ID, Attempt: f.Attempt, Digest: x.unit.Digest, Facts: f.Facts, Maker: f.Maker, Checker: checker.Basis, Count: len(x.parts)}
	return openingSetup{maker: maker, checker: checker, review: review, basis: basis}, nil
}

// openingGroup 先取在册现职范围，再按完整双人授权重算主岗与实际容量。
func (x *openingSession) openingGroup() (perstore.OpeningGroup, error) {
	group := perstore.OpeningGroup{Day: x.access.q.Date}
	if err := x.openingLoadFacts(&group); err != nil {
		return perstore.OpeningGroup{}, err
	}
	// 先装载全部现职公司，再按完整范围重核双方授权。
	setup, err := x.openingSetup(openingWorkAreas(group.Active))
	if err != nil {
		return perstore.OpeningGroup{}, err
	}
	group.Frozen, group.Current, group.Review = setup.basis, setup.basis, setup.review
	// 同名候选及其结论按当前代重算，未核清前不能进入采用计划。
	if err = x.openingNames(&group); err != nil {
		return perstore.OpeningGroup{}, err
	}
	jobs, err := x.openingSeats(&group, setup.maker)
	if err != nil {
		return perstore.OpeningGroup{}, err
	}
	err = x.openingCapacity(&group, jobs)
	group.Complete = err == nil
	return group, err
}

// openingLoadFacts 仅对在册人员装载现值、在职、号史与在办事实。
func (x *openingSession) openingLoadFacts(group *perstore.OpeningGroup) error {
	if x.frozen.Person == 0 {
		return nil
	}
	return x.loadOpeningFacts(group)
}

// openingCapacity 在已持锁事务内读取实际岗位容量和占用。
func (x *openingSession) openingCapacity(group *perstore.OpeningGroup, jobs []data.SeatJob) error {
	q := x.lookup
	doc := data.SeatDocument{TenantID: q.Tenant, BookID: q.Book, CaseID: x.rev.CaseID, RevisionID: x.rev.ID}
	return data.SeatOrder{Document: doc, Jobs: jobs}.OpeningCapacity(x.ctx, x.Tx, group)
}

// openingFacts 在册补缺读取现值、在职、号史与在办，不把文件当现状。
func (x *openingSession) loadOpeningFacts(group *perstore.OpeningGroup) error {
	q := x.lookup
	in := data.OpeningFactQuery{Tenant: q.Tenant, Person: x.frozen.Person, Root: x.frozen.Subject, Keys: x.vault.Keys, At: x.Now, Companies: x.openingCompanies()}
	return data.LoadOpeningFacts(x.ctx, x.Tx, in, group)
}

// openingSeats 同时生成岗位计划与实占核对项。
func (x *openingSession) openingSeats(group *perstore.OpeningGroup, maker per.ActionAuthority) ([]data.SeatJob, error) {
	var jobs []data.SeatJob
	for i, y := range x.parts {
		row, err := y.openingRow(maker.Areas[i])
		if err != nil {
			return nil, err
		}
		group.Rows = append(group.Rows, row)
		jobs = append(jobs, data.SeatJob{Need: row.Job, Company: y.post.EmployerKey, OrgID: y.post.OrgID, Position: y.post.PositionKey, Share: "1", Occupancy: row.Job.Job})
	}
	return jobs, nil
}

// openingRow 实占起点和历史入职日分别保存，不能倒推金额和试用。
func (x *openingSession) openingRow(area per.ActionArea) (perstore.OpeningRow, error) {
	v, f := x.row.Values, x.frozen
	profile, err := x.profileRefs()
	if err != nil {
		return perstore.OpeningRow{}, err
	}
	pay, err := x.payRef()
	if err != nil {
		return perstore.OpeningRow{}, err
	}
	day := x.rule.Day.Format(time.DateOnly)
	job := per.SeatNeed{Kind: "PRIMARY", Job: fmt.Sprintf("open-%d-%d", x.rev.ID, x.row.Line), FTE: "1", Quota: x.post.QuotaKey, Period: orgfacts.Period{From: day}}
	// 核准前仅使用加密原行的来源，采用时改为本人密封说明的引用。
	terms := x.row.IssueTerms()
	job.Labor = terms.Arrangement.Relation == "LABOR"
	if terms.Capacity == "EXEMPT" {
		job.Exempt, job.Reason = true, x.origin
	}
	return perstore.OpeningRow{Origin: x.origin, Area: area, Number: v["原工号"], Person: f.Subject, Profile: profile, Pay: pay, HiredOn: v["入职日期"], TrialEnd: v["试用期结束日期"], Enabled: day, Job: job}, nil
}

// applyOpening 核对、建档、转实和回执在同一事务，任一步失败均无结果。
func (x *openingSession) applyOpening(ev OpeningEvidence) error {
	decision, err := data.InspectOpening(x.ctx, x.Tx, x.lookup.Tenant, func() (data.OpeningAttempt, error) { return ev.checked(x.ctx, x.Tx, x.Actor) })
	if err != nil {
		return err
	}
	if decision.Action == "RETURN" && ev.Verdict == "RETURN" {
		return x.returnOpening(ev)
	}
	if decision.Action != "APPLY" || ev.Verdict != "PASS" {
		return roles.ErrConflict
	}
	return x.adoptOpening(ev, decision)
}

// adoptOpening 只有明确核准的完整计划可以采用。
func (x *openingSession) adoptOpening(ev OpeningEvidence, decision perstore.OpeningDecision) error {
	proof, err := x.signOpening(ev)
	if err != nil {
		return err
	}
	// 只有实际落下独立核准证据才可建档。
	in, err := x.prepareInstall(decision.Plan, proof)
	if err != nil {
		return err
	}
	err = ev.bind(x.ctx, x.Tx, decision, func(_ context.Context, _ *ent.Tx, plan perstore.OpeningPlan) error {
		return x.installOpening(plan, in)
	})
	if err != nil {
		return err
	}
	return x.openingEffect()
}

// signOpening 使用已有镜像核对服务，禁止直接把待核改为核准或退回。
func (x *openingSession) signOpening(ev OpeningEvidence) (string, error) {
	req := x.openingRequest("PER_REVIEW")
	req.ObjectKey = fmt.Sprintf("revision:%d", x.rev.ID)
	c, err := x.record(req, fmt.Sprint(x.rev.ID), "COMPLETED")
	if err != nil {
		return "", err
	}
	x.command = c
	x.linkParts()
	a := perstore.OpeningSubmission{Attempt: ev.Attempt, Receipt: ev.Receipt, Group: ev.Group, Binding: x.binding}
	// 按实际核对行对应各自的原件。
	a.Originals = map[int]perstore.OpeningOriginal{}
	for _, y := range x.parts {
		a.Originals[y.row.Line] = perstore.OpeningOriginal{Row: y.row, Store: y.post.OrgID}
	}
	a.Checks = map[int64]perstore.OpeningCheckRef{x.lookup.Book: {Version: x.rev.Version, Command: c.ID}}
	if ev.Verdict == "RETURN" {
		return a.Return(x.ctx, x.Tx, x.Actor, x.in.ReturnReason)
	}
	return a.Approve(x.ctx, x.Tx, x.Actor)
}

// openingPeriods 同一组可由不同人逐位签署，按原签署人的现权批量复算。
func (x *openingSession) openingPeriods(rows []perstore.Candidate, reviews []*ent.HcmPerReview) error {
	var candidates []*perstore.Candidate
	for i := range rows {
		if rows[i].Photo == "NEVER" || rows[i].Photo == "PURGED" {
			candidates = append(candidates, &rows[i])
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	// 当前采用人不能替代原同名核对人提供历史工作权限。
	session := *x.workSession
	a := x.Actor
	key := scopeproof.Key{TenantID: a.TenantID, BookID: a.BookID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, At: x.Now}
	team, err := scopeproof.TeamAt(x.ctx, x.Tx.Client(), key)
	if err != nil {
		return err
	}
	session.team = team
	n := namePeriodScope{workSession: &session, day: x.access.q.Date, jobs: map[int64]*ent.HcmPerEmployment{}, reviewers: openingReviewers(reviews)}
	return n.periods(candidates, x.lookup.Tenant)
}

// openingReviewers 只采信本代已签署核查行的实际成员。
func openingReviewers(rows []*ent.HcmPerReview) map[int64]uint32 {
	out := map[int64]uint32{}
	for _, r := range rows {
		if r.CheckMemberID != nil && r.CandidateID != nil {
			out[*r.CandidateID] = uint32(*r.CheckMemberID)
		}
	}
	return out
}

// openingNames 从 REVIEW 原单读取候选，并按逐人结论补齐回避与证明。
func (x *openingSession) openingNames(group *perstore.OpeningGroup) error {
	q := x.lookup
	doc, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.RevisionID(x.rev.ID), d.Kind("REVIEW")).Only(x.ctx)
	if err != nil {
		return err
	}
	// 采用前按原派发口径重核已下结论的同名核对人。
	repo := x.vault
	repo.Reviewers = DispatchOpeningNameReviewers
	state, err := data.OpeningNameStateFor(data.OpeningNameCall{Context: x.ctx, Tx: x.Tx, Repo: repo, Docket: doc, At: x.Now, Periods: x.openingPeriods, CheckBinding: x.binding})
	if err != nil {
		return err
	}
	group.Names = state.Names
	group.Review.Candidates = state.Candidates
	group.Review.Handlers = state.Handlers
	group.Review.Members = state.Members
	return nil
}
