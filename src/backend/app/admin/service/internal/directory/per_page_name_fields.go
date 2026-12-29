// 同名核对仅按本次任务核验过的证件用途读取双方资料。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// nameFields 沿用本次详情的当前整组授权，不使用其他经办或名册来源补权。
func (x *workSession) nameFields(out *api.NameTask, store data.SecretRepo, res nameReviewResult) error {
	store.Session = x.Actor
	out.SubjectFields = map[string]string{"name": res.Review.Query.Name}
	out.CandidateFields = map[string]string{"name": out.Candidates[0].DisplayName}
	if res.Docket.Kind == "ENTRY" {
		if err := x.nameEntryDocument(out, store, res.Docket); err != nil {
			return err
		}
	}
	// 只认本候选在核权时锁定的未截止工作，不能改用曾经的工号。
	if len(res.Candidate.Works) == 0 {
		return nil
	}
	return x.nameCandidateDocument(out, store, res.Candidate.Works[0])
}

// nameEntryDocument 新员工没有工作，只从所核本版入职单查验证件。
func (x *workSession) nameEntryDocument(out *api.NameTask, store data.SecretRepo, d *ent.HcmPerDocket) error {
	form, err := data.EntryFormForDocket(x.ctx, x.Tx, d, x.Now)
	if err != nil || form.Content.Fields["identity.number"].Ref <= 0 {
		return err
	}
	keys := []string{"identity.number"}
	q := data.EntryUnsealQuery{Docket: d, Form: form, Fields: keys, Allowed: keys}
	if _, err = q.ExcludeCleared(x.ctx, x.Tx); err != nil {
		return err
	}
	// 查阅和任务详情须在同一事务，留证失败不提交。
	values, err := (data.EntryUnseal{Store: store}).ReviewValues(x.ctx, x.Tx, q, x.me.BindingID)
	if v := values["identity.number"]; v != "" {
		out.SubjectFields["identity.number"] = v
	}
	return err
}

// nameCandidateDocument 有效用途和保留期均由本工作查阅入口重验。
func (x *workSession) nameCandidateDocument(out *api.NameTask, store data.SecretRepo, id int64) error {
	job, err := x.Tx.HcmPerEmployment.Get(x.ctx, id)
	if err != nil {
		return err
	}
	scope := orgDigest("checkName", out.ReviewId, out.Generation, out.CandidateId, id)
	raw, err := store.DailyDocument(x.ctx, x.Tx, data.DailyDocumentRead{Job: job, Binding: x.me.BindingID, Scope: scope})
	defer clear(raw)
	if len(raw) > 0 {
		out.CandidateFields["identity.number"] = string(raw)
	}
	return err
}
