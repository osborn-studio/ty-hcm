// 员工入职列表按本单当版资料和权限显示实际缺项及比对疑问。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	task "go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/per"
	"slices"
	"strings"
)

// entryQuestionNames 仅公开可读资料的中文名。
var entryQuestionNames = map[string]string{"name": "姓名", "phone": "手机号", "identity.kind": "证件类型", "identity.number": "证件号码", "identity.photo": "证件照片", "bank.name": "开户银行", "bank.number": "银行卡号", "bank.photo": "银行卡照片", "bank.holder": "持卡人", "registration": "入职登记表", "materials": "其他材料", "arrangement": "用工安排"}

// entryQuestions 非经办身份只列进度。
func (p *pageTicket) entryQuestions(q *data.PageRead) {
	if p.duty != "handle" || !p.t.currentOwner() || p.facts.Unknown {
		return
	}
	q.Visible = map[string]bool{}
	for k := range entryQuestionNames {
		q.Visible[k] = p.read(k)
	}
	if p.read("verification") {
		q.Commands = p.returnRefs
	}
}

// appendQuestions 去重后稳定列出所有获权问题。
func (p *pageTicket) appendQuestions(q *data.PageRead) {
	slices.Sort(q.Missing)
	var items []string
	for _, key := range slices.Compact(q.Missing) {
		label := entryQuestionNames[key]
		if reason := q.Notes[key]; reason != "" {
			label += "（" + reason + "）"
		}
		items = append(items, label)
	}
	if len(items) > 0 {
		p.row.Situation += "，待补：" + strings.Join(items, "、")
	}
}

// entryNotices 按修订和比对依据批量取当前结论。
func (x *workSession) entryNotices(rows map[int64]*pageTicket) error {
	if len(rows) == 0 {
		return nil
	}
	revisions, jobs, byBasis := entryQuestionsByBasis(rows)
	if err := x.pageReturnTasks(revisions); err != nil {
		return err
	}
	// 按核验依据批量取结论，不传回原始读数。
	results, err := data.PagePhotoResults(x.ctx, x.Tx, jobs)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		byBasis[j.Basis].appendResult(j.Field, results[j.Basis])
	}
	return nil
}

// entryQuestionsByBasis 分别索引核验依据和审批前版。
func entryQuestionsByBasis(rows map[int64]*pageTicket) (map[int64]*pageTicket, []per.PhotoRequest, map[string]*pageTicket) {
	revisions := map[int64]*pageTicket{}
	var jobs []per.PhotoRequest
	byBasis := map[string]*pageTicket{}
	for _, p := range rows {
		if p.facts.Unknown || p.duty != "handle" || !p.t.currentOwner() {
			continue
		}
		// 退回意见与本版识别提示各自按权限取数。
		if p.doc.Stage == "RETURNED" && p.t.row.PreviousID != nil && p.read("opinion") {
			revisions[*p.t.row.PreviousID] = p
		}
		for _, j := range p.noticeJobs() {
			jobs = append(jobs, j)
			byBasis[j.Basis] = p
		}
	}
	return revisions, jobs, byBasis
}

// pageReturnTasks 只认本次后继稿的直属退回任务。
func (x *workSession) pageReturnTasks(rows map[int64]*pageTicket) error {
	if len(rows) == 0 {
		return nil
	}
	var ids []int64
	for id := range rows {
		ids = append(ids, id)
	}
	// 只查当前账套内已经退回的任务。
	tasks, err := x.Tx.HcmTask.Query().Where(task.TenantID(int64(x.Actor.TenantID)), task.BookID(x.Actor.BookID), task.RevisionIDIn(ids...), task.State("RETURNED")).Select(task.FieldRevisionID, task.FieldReason).All(x.ctx)
	if err != nil {
		return err
	}
	for _, v := range tasks {
		if v.Reason != nil && *v.Reason != "" {
			rows[v.RevisionID].row.Situation += "，退回原因：" + *v.Reason
		}
	}
	return nil
}

// noticeJobs 只查具备本单核验与来源字段权限的当前照片。
func (p *pageTicket) noticeJobs() []per.PhotoRequest {
	if p.doc.Stage != "VERIFY" || !p.read("verification") || !p.t.handlerPermit(p.t.me, "verify", "VERIFY") {
		return nil
	}
	var jobs []per.PhotoRequest
	for _, field := range []per.PhotoField{per.IDName, per.IDType, per.IDNumber, per.IDExpiry, per.CardBank, per.CardNumber, per.CardHolder} {
		if !p.t.photoGrant(fieldStep{state: "VERIFY", action: "verify", writes: []string{"verification"}}, photoSources(field)) {
			continue
		}
		if j, err := data.CurrentReadingPhoto(p.doc, field, p.row.EffectiveOn); err == nil {
			jobs = append(jobs, j)
		}
	}
	return jobs
}

// appendResult 不把正常结论或机器原文带到名单。
func (p *pageTicket) appendResult(field per.PhotoField, result per.PhotoResult) {
	names := map[per.PhotoField]string{per.IDName: "证件姓名", per.IDType: "证件类型", per.IDNumber: "证件号码", per.IDExpiry: "有效期", per.CardBank: "开户银行", per.CardNumber: "银行卡号", per.CardHolder: "持卡人"}
	switch result {
	case per.Different, per.Obscured, per.Unprinted, per.ExpiredID:
		p.row.Situation += "，" + names[field] + string(result)
	}
}
