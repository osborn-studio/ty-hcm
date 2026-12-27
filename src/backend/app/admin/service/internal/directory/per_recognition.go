// 本机识别仅凭当前核准的经办或本人资格领取，人工核实始终独立要求核验权。
package directory

import (
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// recognitionAccess 引擎版本来自当前本机装配，不从请求载荷选择。
type recognitionAccess struct {
	OriginalAccess        // 复用办理人、锁内会话和原单。
	engine         string // 当前版本。
}

// Recognition 把实时核验与本机识别的取图边界连在同一笔事务里。
func (a OriginalAccess) Recognition(engine string) data.RecognitionRepo {
	r := recognitionAccess{a, engine}
	store := a.Store
	store.Session = a.Workflow.Editor.Actor
	store.Authorize = r.photoPermit
	return data.RecognitionRepo{Store: store, Lease: time.Minute, Guard: r.guard}
}

// photoPermit 只允许已通过当前任务守卫的本机读取，不开放普通下载。
func (a recognitionAccess) photoPermit(_ context.Context, _ *ent.Tx, q data.SecretRead) (string, error) {
	m := a.Workflow.Editor.Actor
	if q.Purpose != "RECOGNITION" || q.Ref.Item != "ASSET" || q.Ref.Tenant != int64(m.TenantID) || q.Book != m.BookID || q.User != int64(m.UserID) || q.Binding <= 0 {
		return "", ErrForbidden
	}
	return orgDigest(q, m.MembershipID, m.Epoch, a.engine), nil
}

// guard 从已锁修订反查当前登记，禁止过版、非本人或失权后继续取图。
func (a recognitionAccess) guard(ctx context.Context, tx *ent.Tx, q data.RecognitionAccess) (data.RecognitionTarget, error) {
	j := q.Job
	if j.Engine != a.engine {
		return data.RecognitionTarget{}, ErrForbidden
	}
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(j.Tenant), d.BookID(j.Book), d.RevisionID(j.Revision), d.Kind("ENTRY")).Only(ctx)
	if err != nil {
		return data.RecognitionTarget{}, ErrForbidden
	}
	t, err := a.materialTicket(ctx, tx, doc.CaseID)
	if err != nil || t.row.ID != j.Revision || t.Value.State != "DRAFT" || !t.recognitionAllowed(q) {
		return data.RecognitionTarget{}, ErrForbidden
	}
	return t.comparison(ctx, tx, j)
}

// comparison 当前到岗日由原稿读取，不能用任务提供的旧日期。
func (t *approvalTicket) comparison(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (data.RecognitionTarget, error) {
	doc := t.pool.docket
	day := t.body.Data.GetArrivalDate()
	current, err := data.CurrentPhoto(doc, j.Field, day, j.Engine)
	if err != nil || current != j {
		return data.RecognitionTarget{}, ErrForbidden
	}
	target, err := data.ComparisonTarget(ctx, tx, doc, current)
	if err != nil {
		return data.RecognitionTarget{}, ErrForbidden
	}
	target.User, target.Member, target.Binding = int64(t.Actor.UserID), int64(t.me.MembershipID), t.me.BindingID
	target.Actor, target.Target.Start = t.me.Person, day
	return target, nil
}

// recognitionAllowed 非本人操作只认当前经办，代录动作不能核实。
func (t *approvalTicket) recognitionAllowed(q data.RecognitionAccess) bool {
	s := docketStep(t.pool.docket)
	if !slices.Contains([]string{"CLAIM", "PHOTO", "FINISH", "REVIEW"}, q.Action) || q.Action == "REVIEW" && s.action != "verify" {
		return false
	}
	owner, ok := t.currentHandler()
	if s.action != "selfFill" && (!ok || owner != workActor(t.me)) {
		return false
	}
	// 两种填写路径仍要求本次确实允许填写该张原件。
	sources := photoSources(q.Job.Field)
	if s.action == "proxyFill" || s.action == "selfFill" {
		key := sources[len(sources)-1]
		if !slices.Contains(s.writes, key) {
			return false
		}
		s.writes = []string{key}
	} else if s.action != "verify" {
		return false
	}
	return t.photoGrant(s, sources)
}

// photoSources 整件授权须覆盖所有可能读到的基础资料。
func photoSources(field per.PhotoField) []string {
	if field == per.CardBank || field == per.CardNumber || field == per.CardHolder {
		return []string{"name", "bank.name", "bank.number", "bank.holder", "bank.photo"}
	}
	return []string{"name", "identity.kind", "identity.number", "identity.photo"}
}

// photoGrant 同一授权必须覆盖动作、门店、状态、原件及核验所用字段，不能拼接角色。
func (t *approvalTicket) photoGrant(s fieldStep, sources []string) bool {
	q := t.approvalRequest(t.me, s.action, "", s.state)
	q.Fields, q.Flow = nil, ""
	a := per.FieldAccess{Subject: fieldPerson(t.pool.docket.SubjectKey, t.aliases), Sources: sources, Fillable: s.writes, UpdateMask: s.writes, Data: map[string]any{}}
	for _, key := range s.writes {
		putFieldLeaf(a.Data, key)
	}
	items := personnelItems(t.team.Catalog)
	// 不以原审批人的查看能力替代当前字段动作。
	for _, r := range t.me.Rows {
		item := items[r.ItemID]
		if item.Action != s.action || r.ObjectID != t.body.Object || r.Kind != "STORE" || r.Key != t.body.Store || r.Group != "" || !matchesRosterLeaf(item, r) {
			continue
		}
		profile, err := scopecatalog.NormalizeProfile(item.Profile)
		if err == nil && a.AllowsVersion(q, []policy.Grant{approvalGrant(q, profile, r)}, t.pool.fields.Matrix) {
			return true
		}
	}
	return false
}
