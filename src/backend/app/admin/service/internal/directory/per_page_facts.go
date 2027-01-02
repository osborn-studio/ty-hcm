// 进度依赖一批原单的报到、同名、关联改动和离职当前安排。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/perstore"
	"google.golang.org/protobuf/proto"
	"time"
)

// pageFacts 同原单的办理快照和修订事实相互隔离。
func (x *workSession) pageFacts(rows []*pageTicket) error {
	cases, revs, jobs := map[int64]*pageTicket{}, map[int64]*pageTicket{}, map[int64]*pageTicket{}
	var ids, versions, work []int64
	for _, p := range rows {
		cases[p.doc.CaseID], revs[p.doc.RevisionID] = p, p
		ids, versions = append(ids, p.doc.CaseID), append(versions, p.doc.RevisionID)
		if p.doc.Kind == "EXIT" && p.doc.EmploymentID != nil {
			jobs[p.doc.RevisionID] = p
			work = append(work, *p.doc.EmploymentID)
		}
	}
	// 同批独立加载，查询数不按原单增加。
	if err := x.pageArrivals(ids, cases); err != nil {
		return err
	}
	if err := x.pageReviews(versions, revs); err != nil {
		return err
	}
	if err := x.pageLinks(ids, cases); err != nil {
		return err
	}
	return x.pageCuts(work, jobs)
}

// pageArrivals 已报到事实贯穿原单的历次改期。
func (x *workSession) pageArrivals(ids []int64, cases map[int64]*pageTicket) error {
	rows, err := x.Tx.HcmPerArrival.Query().Where(a.TenantID(int64(x.Actor.TenantID)), a.BookID(x.Actor.BookID), a.CaseIDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	byCase := map[int64][]*ent.HcmPerArrival{}
	for _, v := range rows {
		byCase[v.CaseID] = append(byCase[v.CaseID], v)
	}
	for id, group := range byCase {
		cases[id].arrivalFacts(group)
	}
	return x.pageLocks(cases)
}

// arrivalFacts 失效消息不阻断未入职，已报到事实不随改期重置。
func (p *pageTicket) arrivalFacts(rows []*ent.HcmPerArrival) {
	p.absenceBlocked = arrivalAbsenceBlocked(rows)
	p.pendingArrival = p.arrivalPending(rows)
	for _, v := range rows {
		if v.Kind != "REPORT" {
			continue
		}
		p.facts.Reported = true
		// 受锁说明只对照本版报到，重新填写前的旧报到不参与。
		if v.RevisionID == p.doc.RevisionID && v.ActualDay != nil {
			p.arrivedBusinessDate = v.ActualDay.Format(time.DateOnly)
		}
		if v.RevisionID == p.doc.RevisionID && (v.LockID != nil && p.facts.Stage == "ARRIVAL" || p.item.Issue == "PER_PERIOD_LOCK" && p.item.Execution == "BLOCKED") {
			p.facts.Stage = "ARRIVAL_LOCKED"
		}
	}
}

// pageReviews 只取当代同名原件，已核不同人不再阻挡。
func (x *workSession) pageReviews(ids []int64, revs map[int64]*pageTicket) error {
	rows, err := x.Tx.HcmPerReview.Query().Where(r.TenantID(int64(x.Actor.TenantID)), r.BookID(x.Actor.BookID), r.RevisionIDIn(ids...), r.KindIn("NAME", "FIELD"), r.StateNEQ("INVALID")).Modify(x.joinCandidateStores).All(x.ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		p := revs[v.RevisionID]
		// 核验原因按原命令归属，查重候选另按查重代次判断。
		if v.Kind == "FIELD" && v.ReasonRef != nil {
			if p.returnRefs == nil {
				p.returnRefs = map[int64]int64{}
			}
			p.returnRefs[*v.ReasonRef] = v.CommandID
		}
		if v.Kind == "NAME" && valueOf(v.MatchEpoch) == p.doc.MatchEpoch && !nameReviewPassed(v) {
			p.facts.NameReview = true
			p.checkCandidateStores(v)
		}
	}
	return x.pageResponses(revs)
}

// pageLinks 在途子单保留原申请一行，避免重复改期和取消。
func (x *workSession) pageLinks(ids []int64, cases map[int64]*pageTicket) error {
	rows, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(int64(x.Actor.TenantID)), d.BookID(x.Actor.BookID), d.RootCaseIDIn(ids...), d.ParentRevisionIDNotNil(), d.StageIn("PENDING", "BLOCKED", "APPROVED", "SUBMIT")).All(x.ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		// 关联单审批中时沿用原单行。
		p := cases[v.RootCaseID]
		// 离职的关联关系由同一根和工作核对，撤回后回到未送审，不再占用。
		if p.doc.Kind == "EXIT" {
			continue
		}
		p.linked = true
		if v.Stage == "PENDING" || v.Stage == "BLOCKED" {
			p.facts.Stage = v.Stage
			if v.Stage == "PENDING" {
				p.facts.Pool.Live = 1
			}
		}
	}
	return nil
}

// pageCuts 最后工作日取实际生效的截止代，不把申请中的日期当作已批准。
func (x *workSession) pageCuts(ids []int64, jobs map[int64]*pageTicket) error {
	if len(ids) == 0 {
		return nil
	}
	tenant := int64(x.Actor.TenantID)
	cuts, err := x.Tx.HcmPerExitCurrent.Query().Where(e.TenantID(tenant), e.BookID(x.Actor.BookID), e.EmploymentIDIn(ids...)).Order(ent.Asc(e.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	// 只匹配本单依据，不混入同工作其他申请。
	for _, v := range cuts {
		p := jobs[v.RevisionID]
		if p != nil && (p.doc.Stage == "APPROVED" || p.doc.Stage == "READY" || v.State == "CONFIRMED") {
			p.usePageCut(v)
		}
	}
	return x.pageFollowups(ids, jobs)
}

// pageFollowups 按当代有效的系统与自填交接核对清除及进度。
func (x *workSession) pageFollowups(ids []int64, jobs map[int64]*pageTicket) error {
	tenant := int64(x.Actor.TenantID)
	follow, err := x.Tx.HcmPerFollowup.Query().Where(f.TenantID(tenant), f.BookID(x.Actor.BookID), f.EmploymentIDIn(ids...), f.SupersededAtIsNil()).All(x.ctx)
	if err != nil {
		return err
	}
	// 资料暂缓同时依据系统核对项和自定义交接。
	return x.exitResults(jobs, follow)
}

// exitFields 读取原因须有同一动作的字段授权和资料矩阵。
func (p *pageTicket) exitFields(result exitResult) {
	t := p.t
	if t.body.Term == nil {
		return
	}
	if p.read("exitReason") {
		q := t.approvalRequest(t.me, "entry", "submit", "DRAFT")
		q.Fields["exitReason"] = "read"
		if t.storePermit(t.me, q, t.body.Store) {
			p.row.ExitReason = proto.String(exitReasonLabel(t.body.Term.Value))
		}
	}
	p.showHandover(result)
}

// exitReasonLabel 离职列表和花名册共同使用核准原因类别，不读取密封说明。
func exitReasonLabel(code string) string {
	return map[string]string{"PERSONAL": "个人原因", "CONTRACT_END": "合同到期", "INTERNSHIP_END": "实习结束", "DISMISSAL": "公司辞退", "OTHER": "其他"}[code]
}

// pageHandover 只返回进度数字，不包含资料和交接备注。
func (p *pageTicket) showHandover(result exitResult) {
	t := p.t
	if !p.read("handover") {
		return
	}
	// 送审已核完的自填项不生成跟进件，两批办结数互不重叠。
	total, done := result.system, result.done
	for _, v := range t.body.Term.Items {
		if v.Kind != "CUSTOM" {
			continue
		}
		total++
		if v.State == "CONFIRMED" {
			done++
		}
	}
	p.row.Handover = proto.String(fmt.Sprintf("%d/%d", min(total, done+result.closed), total))
}

// pageResponses 只查实际代录修订，返回结果不含证据原文。
func (x *workSession) pageResponses(revs map[int64]*pageTicket) error {
	var docs []*ent.HcmPerDocket
	for _, p := range revs {
		if p.doc.Kind == "ENTRY" && p.facts.ByHR {
			docs = append(docs, p.doc)
		}
	}
	result, err := perstore.PageProxyResponses(x.ctx, x.Tx, docs)
	if err != nil {
		return err
	}
	for id, response := range result {
		revs[id].facts.Response = response
	}
	return nil
}
