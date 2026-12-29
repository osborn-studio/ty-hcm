// 在职录入的模板、待核和退回页面共用原办理动作与企业锁。
package directory

import (
	"context"
	"crypto/rand"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// OpeningTemplate 按本账套核准的日期、门店和表头下载空表。
func (s SelfAccess) OpeningTemplate(ctx context.Context, in *api.OpeningTemplateRequest) (out *api.OpeningTemplateReply, err error) {
	err = s.fileAction(ctx, in.ObjectId, fileAccess{"enroll_submit", false}, func(j *importSession) error {
		if !matchKey(in.RequestId) || !matchKey(in.TemplateKey) {
			return roles.ErrInvalid
		}
		q := perstore.Lookup{Tenant: int64(j.Actor.TenantID), Book: j.Actor.BookID, Day: j.validToday(), Store: j.store, Key: in.TemplateKey}
		// 不能用新人入职模板或过期版本替代。
		if _, e := perstore.LoadImportTemplate(ctx, j.Tx.Client(), q, perfile.OpeningLayout); e != nil {
			return e
		}
		raw, e := perfile.OpeningLayout.Template(nil)
		out = &api.OpeningTemplateReply{Content: raw}
		return e
	})
	return out, err
}

// openingPage 本请求内按可见人组生成名单版本。
type openingPage struct {
	*openingSession                         // 当前授权
	inPage          *api.OpeningPageRequest // 只读请求
	action          string                  // 核对或修改退回件
	version         string                  // 授权后的人组版本
	people          []*openingItem          // 有权的一人一组
	fields          perstore.FieldVersions  // 公司与店版矩阵
}

// openingItem 一份冻结人组对应一项独立决定。
type openingItem struct {
	doc   *ent.HcmPerDocket       // 原启用核对单
	rev   *ent.HcmRevision        // 冻结修订
	f     openingFrozen           // 加密引用和提交人
	lines []*ent.HcmPerImportLine // 公司行
	same  bool                    // 在册同名
}

// openingRead 先检查操作资格，再处理分页和名单版本。
func (s SelfAccess) openingRead(ctx context.Context, in *api.OpeningPageRequest, detail bool, run func(*openingPage) error) error {
	action := "enroll_check"
	if in.Returned {
		action = "enroll_submit"
	}
	return s.fileAction(ctx, in.ObjectId, fileAccess{action, true}, func(j *importSession) error {
		if in.Size > 100 || detail != (in.BatchKey != "") || in.Page > 1 && in.Version == "" || len(in.Version) > 64 || len(in.BatchKey) > 64 {
			return roles.ErrInvalid
		}
		q := perstore.Lookup{Tenant: int64(j.Actor.TenantID), Book: j.Actor.BookID, Day: j.validToday(), Store: j.store}
		p := &openingPage{openingSession: &openingSession{importSession: j, lookup: q}, inPage: in, action: action}
		// 仅以当前范围重新计数，失效凭据不能翻页。
		return p.readCurrent(detail, run)
	})
}

// readCurrent 直接访问无权批次时不透露原名单人数。
func (p *openingPage) readCurrent(detail bool, run func(*openingPage) error) error {
	in := p.inPage
	if err := p.load(); err != nil {
		return err
	}
	if detail && len(p.people) == 0 {
		return roles.ErrForbidden
	}
	if in.Version != "" && in.Version != p.version {
		return roles.ErrConflict
	}
	return run(p)
}

// openingWindow 先过滤再按人或批次分页，避免乘法溢出。
func openingWindow[T any](v []T, in *api.OpeningPageRequest) []T {
	n := uint64(in.Size)
	if n == 0 {
		n = 20
	}
	start := min(uint64(max(in.Page, 1)-1)*n, uint64(len(v)))
	return v[start:min(start+n, uint64(len(v)))]
}

// OpeningList 同一次上传的各个独立人组合并成一个待办。
func (s SelfAccess) OpeningList(ctx context.Context, in *api.OpeningPageRequest) (out *api.OpeningListReply, err error) {
	err = s.openingRead(ctx, in, false, func(p *openingPage) error {
		var e error
		out, e = p.tasks()
		return e
	})
	return out, err
}

// tasks 只加载本页原提交人的实名。
func (p *openingPage) tasks() (*api.OpeningListReply, error) {
	var keys []string
	batches := map[string][]*openingItem{}
	for _, v := range p.people {
		if batches[v.f.Batch] == nil {
			keys = append(keys, v.f.Batch)
		}
		batches[v.f.Batch] = append(batches[v.f.Batch], v)
	}
	out := &api.OpeningListReply{Total: uint32(len(keys)), Version: p.version}
	// 先截页再批量补姓名与查看记录。
	var first []*openingItem
	for _, key := range openingWindow(keys, p.inPage) {
		rows := batches[key]
		first = append(first, rows[0])
		out.Items = append(out.Items, &api.OpeningTask{Title: "录入在职员工", BatchKey: key, People: uint32(len(rows)), SubmittedAt: rows[0].rev.SubmittedAt.Format(time.RFC3339)})
	}
	return out, p.handlers(out, first)
}

// handlers 展示提交人时只读原绑定所属企业的实名。
func (p *openingPage) handlers(out *api.OpeningListReply, rows []*openingItem) error {
	// 空页无需查询原绑定。
	if len(rows) == 0 {
		return nil
	}
	var ids []int64
	for _, v := range rows {
		ids = append(ids, v.f.Binding)
	}
	names, err := pageHandlers(p.ctx, p.Tx, p.Actor.TenantID, ids)
	if err != nil {
		return err
	}
	// 提交人缺名时不以账号替代。
	for i, v := range rows {
		out.Items[i].Submitter = handlerLabel(names, v.f.Binding)
	}
	return p.logViews(rows, "OPENING_LIST")
}

// logViews 在同一事务中整批记录，留痕失败不得交付。
func (p *openingPage) logViews(rows []*openingItem, field string) error {
	var logs []*ent.HcmPerViewLogCreate
	for _, v := range rows {
		d := v.doc
		digest := orgDigest(p.version, p.binding, d.RevisionID, field)
		row := p.Tx.HcmPerViewLog.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).SetRevisionID(d.RevisionID).
			SetUserID(int64(p.Actor.UserID)).SetBindingID(p.binding).SetPurpose("DETAIL").SetFieldCode(field).SetSecretID(v.f.Ref.ID).
			SetTraceKey(workflowTrace(p.ctx)).SetScopeDigest(digest).SetReadKey(rand.Text()).SetPhase("GRANTED")
		logs = append(logs, row)
	}
	if len(logs) == 0 {
		return nil
	}
	return p.Tx.HcmPerViewLog.CreateBulk(logs...).Exec(p.ctx)
}

// valid 拒绝不同修订、原单或用途之间的错配。
func (v *openingItem) valid() bool {
	d, f := v.doc, v.f
	if v.rev == nil || v.rev.CaseID != d.CaseID || v.rev.SubmittedAt == nil || len(v.lines) == 0 || f.Ref.Item != "TEMP" {
		return false
	}
	return v.storeAt(0) > 0 && v.linesMatch() && d.RevisionID > 0 && f.Subject == d.SubjectKey && f.Facts == d.BasisDigest && f.Binding == d.OwnerBindingID
}

// linesMatch 原行不能来自别组或不同命令。
func (v *openingItem) linesMatch() bool {
	d, f := v.doc, v.f
	for _, l := range v.lines {
		if l.CommandID == nil || *l.CommandID != *v.lines[0].CommandID || l.CaseID == nil || *l.CaseID != d.CaseID || l.GroupID != v.lines[0].GroupID || l.AttemptKey != f.Attempt || l.SubjectKey != f.Subject {
			return false
		}
	}
	return true
}
