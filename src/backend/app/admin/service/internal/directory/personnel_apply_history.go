// 历史采用在专用固定流程内复核，只改变历史记录的采用状态。
package directory

import (
	"context"
	"crypto/rand"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	// 历史内容仅由原件和审批记录提供。
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// historyBasis 除原件外固定同一批内的主组，重排不会改变核准摘要。
type historyBasis struct {
	perstore.HistoryProof
	Key string
}

// PublishHistoryRule 历史不能借用入职的审批节点。
func (w Workflow) PublishHistoryRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return w.publishPersonnel(ctx, in, "history")
}

// historyApplication 同一批准依据须完整覆盖这次采用。
func (a *applyRun) historyApplication(x *importSession, g *ent.HcmPerGroup, d perfile.Group) (applicationRef, error) {
	v := groupOrigin(d).Values
	for _, r := range d.Rows {
		if r.Tab != "历史" || r.Values["原批准依据"] != v["原批准依据"] || r.Clear != "" {
			return applicationRef{}, roles.ErrConflict
		}
	}
	proof, err := x.proofs([]perfile.Group{d})
	// 批准行参与版本校验。
	if err != nil {
		return applicationRef{}, err
	}
	if proof[v["来源键"]] == nil {
		return applicationRef{}, roles.ErrConflict
	}
	h := &historyBasis{Key: g.GroupKey, HistoryProof: perstore.HistoryProof{Policy: proof[v["来源键"]].ID,
		Source: a.cfg.Source, Reference: v["原批准依据"], Digest: d.Digest}}
	return a.reviewDraft(x, h, g, d)
}

// reviewDraft 按原单据的固定表单生成独立复核草稿。
func (a *applyRun) reviewDraft(x *importSession, h *historyBasis, g *ent.HcmPerGroup, d perfile.Group) (applicationRef, error) {
	v := groupOrigin(d).Values
	day := v["开始日"]
	p := entryPayload{History: h, Key: v["来源键"], Version: v["来源版本"], Digest: g.Digest, Segment: rand.Text(), Owner: x.access.q.Actor,
		Object: x.object, Store: x.store, Data: &api.PersonnelDraftData{ArrivalDate: &day}}
	company, err := x.historyCompany(p, x.validToday().Format("2006-01-02"))
	if err != nil {
		return applicationRef{}, err
	}
	// 已采用的历史不能因复传再建复核单。
	prev, err := a.previous(x, g, d)
	if err != nil || prev.revision != 0 {
		return prev, err
	}
	return x.newHistory(g, p, company)
}

// newHistory 不创建正式人员、雇佣、任职或名额占用。
func (x *importSession) newHistory(g *ent.HcmPerGroup, p entryPayload, company string) (applicationRef, error) {
	c, err := x.Tx.HcmCase.Create().SetTenantID(g.TenantID).SetBookID(g.BookID).SetBusinessCode("PER").
		SetObjectKey(rand.Text()).SetCompanyKey(company).Save(x.ctx)
	if err != nil {
		return applicationRef{}, err
	}
	p.Data.EmployerKey = &company
	e := entrySession{workSession: x.workSession, access: x.access, store: x.store}
	e.owner.BindingID = x.binding
	return e.historyRef(c.ID, p)
}

// historyRef 保留原始申请号和修订号。
func (e *entrySession) historyRef(id int64, p entryPayload) (applicationRef, error) {
	out, err := e.initialRevision(id, p)
	if err != nil {
		return applicationRef{}, err
	}
	return draftRef(out)
}

// historyCompany 按当前业务日复查，不能信任旧草稿中的公司。
func (x *workSession) historyCompany(p entryPayload, date string) (string, error) {
	version, err := per.RecordID(p.Version)
	if err != nil {
		return "", roles.ErrConflict
	}
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return "", err
	}
	q := perstore.Lookup{Tenant: int64(x.Actor.TenantID), Book: x.Actor.BookID, Day: day, Store: p.Store, Key: p.Key, Version: version}
	return q.HistorySource(x.ctx, x.Tx.Client(), p.History.HistoryProof)
}

// historyDigest 提交和每次批准都重新验证原件与对应的核准来源。
func (t *approvalTicket) historyDigest(version int64) (string, error) {
	p := t.body.entryPayload
	loc, err := time.LoadLocation(t.team.Book.TimeZone)
	if err != nil {
		return "", err
	}
	company, err := t.historyCompany(p, t.Now.In(loc).Format(time.DateOnly))
	if err != nil || company != t.record.CompanyKey {
		return "", ErrConflict
	}
	t.body.SourceSystem = p.History.Source
	return orgDigest(t.Value.Owner, t.row.ID, version, t.fixed.row.ID, t.fixed.rule, p), nil
}

// adoptHistory 终审只确认历史采用，不派发当前入职执行。
func (t *approvalTicket) adoptHistory() error {
	if t.Value.Owner.PersonKey == t.me.Person {
		return ErrForbidden
	}
	p := t.body
	n, err := t.Tx.HcmPerGroup.Update().Where(hcmpergroup.CaseID(t.row.CaseID), hcmpergroup.BookID(t.row.BookID),
		hcmpergroup.TenantID(t.row.TenantID), hcmpergroup.GroupKey(p.History.Key), hcmpergroup.Digest(p.Digest),
		hcmpergroup.State("ACCEPTED")).SetState("APPLIED").AddVersion(1).SetUpdatedAt(t.Now).Save(t.ctx)
	// 没有关联组时不能写入虚假的成功回执。
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	return nil
}
