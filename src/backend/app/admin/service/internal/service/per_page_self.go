// 本人材料只从本次专用会话及当前表单引用投影。
package service

import (
	"context"
	"errors"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// selfPolicy 本单归属门店的核准版本，不接受外部传入资料列。
func selfPolicy(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (perstore.FieldVersion, error) {
	versions, err := perstore.LoadFieldVersions(ctx, tx.Client(), d.TenantID, []string{d.CompanyKey})
	if err != nil {
		return perstore.FieldVersion{}, err
	}
	v, ok := versions.Resolve(d.CompanyKey, d.OrgID)
	if !ok {
		return v, roles.ErrForbidden
	}
	return v, nil
}

// selfMaterials 页面只给本人当前可核看的材料，不含密文及识别原文。
func (r selfFactsLoad) selfMaterials(f *EntryFacts) error {
	v, err := selfPolicy(r.ctx, r.tx, r.entry.Row)
	if err != nil {
		return err
	}
	files, err := r.liveFiles(v.Matrix)
	if err != nil {
		return err
	}
	return r.selfFileHints(f, v.Matrix, files)
}

// selfFileHints 只有可见字段和照片才能获得本人填写提示。
func (r selfFactsLoad) selfFileHints(f *EntryFacts, m per.FieldMatrix, files []*ent.HcmPerAsset) error {
	var err error
	visible := map[string]bool{}
	for k := range f.Values {
		visible[k] = m.Allows("selfView", k, false)
	}
	// 持卡人随姓名派生，并非本人可填字段。提示仍要求该字段和卡照同时获权。
	visible["bank.holder"] = visible["name"] && m.Allows("selfView", "bank.holder", false)
	// 原件只有通过本版在用校验后才能关联识别提示。
	for _, row := range files {
		visible[per.OriginalField(row.Category)] = true
		f.Page.Materials = append(f.Page.Materials, &api.MyEntryMaterial{Category: row.Category, Sequence: row.Seq, Edition: row.Edition, Status: "SUBMITTED", AssetId: row.ID})
	}
	f.Page.Hints, err = entryHints(r.ctx, r.tx, r.entry.Row, visible)
	if err != nil {
		return err
	}
	return r.answerInfo(f, m)
}

// liveFiles 先筛字段再按本单有效密文和原件批量查真实序号。
func (r selfFactsLoad) liveFiles(m per.FieldMatrix) ([]*ent.HcmPerAsset, error) {
	var ids, secrets []int64
	for _, file := range r.entry.Form.Content.CurrentOriginals() {
		if m.Allows("selfView", per.OriginalField(file.Category), false) {
			ids = append(ids, file.ID)
			secrets = append(secrets, file.Secret)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// 已清除及撤用原件不返回取件定位。
	d := r.entry.Row
	live, err := r.tx.HcmPerSecret.Query().Where(s.TenantID(d.TenantID), s.CaseID(d.CaseID), s.IDIn(secrets...), s.PurgedAtIsNil()).IDs(r.ctx)
	if err != nil {
		return nil, err
	}
	return r.tx.HcmPerAsset.Query().Where(a.TenantID(d.TenantID), a.IDIn(ids...), a.SecretIDIn(live...), a.SupersededAtIsNil()).
		Select(a.FieldID, a.FieldCategory, a.FieldSeq, a.FieldEdition).Order(ent.Asc(a.FieldCategory, a.FieldSeq)).All(r.ctx)
}

// answerInfo 本人只能看确认时间线及异议处置，不解封经办说明。
func (r selfFactsLoad) answerInfo(f *EntryFacts, m per.FieldMatrix) error {
	if !m.Allows("selfView", "confirmation", false) {
		return nil
	}
	if f.AnswerState != "" {
		f.Page.AnswerState = &f.AnswerState
	}
	if f.Form.Mode != "PROXY" && !f.Reopened {
		return nil
	}
	return r.proxyOutcome(f)
}

// proxyOutcome 当前修订须有对应代录证据。
func (r selfFactsLoad) proxyOutcome(f *EntryFacts) error {
	v, err := r.entry.ProxyRecord(r.ctx, r.tx)
	if errors.Is(err, flow.ErrConflict) {
		return nil
	}
	if err != nil {
		return err
	}
	// 重开的资料只重认，不伪记代录时刻。
	if !v.Reopened && !v.Recorded.IsZero() {
		at := v.Recorded.UTC().Format(time.RFC3339)
		f.Page.ProxyAt = &at
	}
	f.Page.AnswerState = &v.Response
	return nil
}
