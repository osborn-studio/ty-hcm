// 入职单各入口只传递已有权限投影，禁止核验读数进入本人安排。
package service

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// entryInfo 本人可查看的公开办理进度和安排显示名。
func (r selfFactsLoad) entryInfo(f *EntryFacts) error {
	doc := r.entry.Row
	page, err := directory.EntryRecords(r.ctx, r.tx, doc, true)
	if err != nil {
		return err
	}
	a := f.Offer
	fields := map[string]string{"company": a.Company, "store": fmt.Sprint(a.Store), "position": a.Position, "department": a.Department, "worksite": a.Worksite, "supervisor": a.Supervisor, "relation": a.Employment}
	page.Names, err = directory.EntryNames(r.ctx, r.tx, doc, fields)
	f.Page = page
	if err != nil {
		return err
	}
	return r.selfMaterials(f)
}

// applyReviewInfo 仅在原单已授权时填入本次可读的扩展字段。
func applyReviewInfo(v *api.EntryVerificationView, p directory.EntryPage) {
	v.Arrangement, v.Names, v.Records = p.Arrangement, p.Names, p.Records
	if p.Zone != "" {
		v.Zone = &p.Zone
	}
	// 退回说明和清除日期均沿用字段授权结果。
	v.Reasons, v.Cleared = p.Reasons, clearedLabels(p.Cleared)
	if p.Handler != "" {
		v.Handler = &p.Handler
	}
	if p.Progress != "" {
		v.Progress = &p.Progress
	}
	if p.Waiting != "" {
		v.Waiting = &p.Waiting
	}
	if p.Bank != "" {
		v.BankVerification = &p.Bank
	}
}

// clearedLabels 不使用旧值填充已清除的资料。
func clearedLabels(dates map[string]string) map[string]string {
	out := map[string]string{}
	for key, date := range dates {
		out[key] = "已清除 " + date
	}
	return out
}

// entryDetailView 只回传原稿定位和办理进度，不加载核验项目。
func entryDetailView(page directory.EntryReviewPage) *api.EntryVerificationView {
	v := &api.EntryVerificationView{Target: verifyTargetView(page.State), Stage: page.State.Stage, Mode: page.State.Mode}
	if c := page.Controls; c != nil {
		v.RevisionNo, v.ExpectedVersion, v.Generation, v.Actions = c.RevisionNo, c.ExpectedVersion, c.Generation, c.Actions
	}
	applyReviewInfo(v, page.Page)
	v.Values = page.Values
	return withOriginals(v, page)
}

// entryRowDetail 按页面指定的用途向行授权服务核实本人权限。
func entryRowDetail(ctx context.Context, w directory.Workflow, id int64, purpose string) (*api.EntryVerificationView, error) {
	page, err := w.EntryRowDetail(ctx, id, purpose == "EDIT_JOB")
	if err != nil {
		return nil, err
	}
	return entryDetailView(page), nil
}
