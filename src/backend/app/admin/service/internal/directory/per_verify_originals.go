// 核验原件与审批原件共用原单、仓储和锁，只按核验职责和当前经办重建定位。
package directory

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// EntryOriginalAccess 核验查看沿用审批原件的仓储与选账，只换用核验用途。
type EntryOriginalAccess struct {
	OriginalAccess // 同一企业资料仓储、登录与选账依据
}

// Route 只按当前办理稿重建核验查看定位，页面不得自带任务、步骤或池行。
func (a EntryOriginalAccess) Route(ctx context.Context, id, asset, edition int64) (per.ViewRoute, error) {
	var out per.ViewRoute
	err := a.Workflow.runPERScope(ctx, &data.PERApprovalScope{Case: id}, false, func(x *workSession) error {
		rows, err := x.approvalTickets(id)
		if err != nil || len(rows) != 1 {
			return ErrForbidden
		}
		out, err = rows[0].entryVerifyRoute(asset, edition)
		return err
	})
	if err != nil {
		return per.ViewRoute{}, err
	}
	return out, nil
}

// entryVerifyRoute 核验查看不携带审批任务或池行，只定位当前原单和经办代次。
// 同一阶段、核验职责、当前经办和当前件版都在进入仓储前先拒绝。
func (t *approvalTicket) entryVerifyRoute(asset, edition int64) (per.ViewRoute, error) {
	d := t.owners.docket
	if t.me == nil || !verifyDocketStage(d.Stage) {
		return per.ViewRoute{}, ErrForbidden
	}
	// 核验阶段只认当前经办；待到岗按改期核验或当面核对分权。
	if d.Stage == "VERIFY" && (int64(t.me.MembershipID) != d.OwnerMember || t.me.BindingID != d.OwnerBindingID) {
		return per.ViewRoute{}, ErrForbidden
	}
	set, err := data.VerifyOriginal(d, asset, edition)
	if err != nil || len(set.Files) != 1 || !t.entryOriginalPermit(set.Files[0].Category) {
		return per.ViewRoute{}, ErrForbidden
	}
	return per.ViewRoute{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, User: int64(t.Actor.UserID),
		Binding: t.me.BindingID, Case: d.CaseID, Revision: d.RevisionID, OwnerEpoch: d.OwnerEpoch, Purpose: "VERIFY"}, nil
}

// verifyDocketStage 只在核验中和待到岗两个阶段开放，退回补录不另行放开。
func verifyDocketStage(stage string) bool {
	return stage == "VERIFY" || data.ArrivalRecheckStage(stage)
}

// Repo 查阅与逐件核验共用同一套实时职责和受控集合。
func (a EntryOriginalAccess) Repo() data.ViewRepo {
	store := a.Store
	store.Session = a.Workflow.Editor.Actor
	return data.ViewRepo{Store: store, Revision: a.revision, Authorize: a.authorize, Verify: a.verify}
}

// revision 当前办理稿、修订和经办代次必须同时吻合，件版由表单精确指定。
func (a EntryOriginalAccess) revision(ctx context.Context, tx *ent.Tx, q per.ViewRequest) (per.OriginalSet, error) {
	r, actor := q.Route, a.Workflow.Editor.Actor
	if r.Purpose != "VERIFY" || r.Tenant != int64(actor.TenantID) || r.Book != actor.BookID || r.User != int64(actor.UserID) {
		return per.OriginalSet{}, ErrForbidden
	}
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(r.Tenant), d.BookID(r.Book), d.CaseID(r.Case),
		d.RevisionID(r.Revision), d.OwnerEpoch(r.OwnerEpoch)).Only(ctx)
	if err != nil {
		return per.OriginalSet{}, ErrForbidden
	}
	set, err := data.VerifyOriginal(doc, q.Asset, q.Edition)
	if err != nil {
		return per.OriginalSet{}, ErrForbidden
	}
	// 用途授权由 authorize 按本次锁内访问人和实际原件统一判断。
	return set, nil
}

// authorize 核验职责和当前经办缺一不可，到岗阶段只放宽经办限制。
func (a EntryOriginalAccess) authorize(ctx context.Context, tx *ent.Tx, r per.ViewRoute, set per.OriginalSet) (per.ViewGrant, error) {
	t, d, err := a.current(ctx, tx, r)
	if err != nil || len(set.Files) != 1 || !t.entryOriginalPermit(set.Files[0].Category) {
		return per.ViewGrant{}, ErrForbidden
	}
	return per.ViewGrant{Route: r, Member: int64(t.me.MembershipID), Qualification: t.Guard,
		Source: orgDigest("verify", d.CaseID, d.RevisionID, d.Version, d.OwnerEpoch, d.Stage, d.EffectiveOn),
		Scope:  orgDigest("verify", d.CaseID, d.RevisionID, d.OwnerEpoch, t.Actor.Epoch, t.team.Catalog.Version), Allowed: true}, nil
}

// Proof 核验命令在自己的事务内回查本次展示记录，返回记录编号。
func (a EntryOriginalAccess) Proof(ctx context.Context, tx *ent.Tx, q per.ViewRequest, key string) (int64, error) {
	id, err := data.ReadEntryViewProof(ctx, tx, data.EntryViewProofQuery{Repo: a.Repo(), Request: q, Key: key})
	if errors.Is(err, data.ErrViewProof) {
		return 0, ErrConflict
	}
	return id, err
}

// verify 在签发三段记录前再核同一份核验职责，不能只用先前授权。
func (a EntryOriginalAccess) verify(ctx context.Context, tx *ent.Tx, g per.ViewGrant) error {
	_, _, err := a.current(ctx, tx, g.Route)
	return err
}

// current 锁内重读当前登录、原单阶段和经办身份，核验阶段只认本人办理。
func (a EntryOriginalAccess) current(ctx context.Context, tx *ent.Tx, r per.ViewRoute) (*approvalTicket, *ent.HcmPerDocket, error) {
	x, err := a.materialSession(ctx, tx)
	if err != nil {
		return nil, nil, ErrForbidden
	}
	rows, err := x.approvalTickets(r.Case)
	if err != nil || len(rows) != 1 {
		return nil, nil, ErrForbidden
	}
	t := rows[0]
	d := t.owners.docket
	if t.me == nil || d.RevisionID != r.Revision || d.OwnerEpoch != r.OwnerEpoch || t.me.BindingID != r.Binding ||
		int64(t.Actor.UserID) != r.User || !verifyDocketStage(d.Stage) {
		return nil, nil, ErrForbidden
	}
	// 核验阶段只有当前经办可看；待到岗及改期阶段按核验职责放开重核。
	if d.Stage == "VERIFY" && (int64(t.me.MembershipID) != d.OwnerMember || t.me.BindingID != d.OwnerBindingID) {
		return nil, nil, ErrForbidden
	}
	return t, d, nil
}

// verifyPermit 逐件核验按核验职责和本店资料矩阵授权，不借审批或到岗资格。
func (t *approvalTicket) verifyPermit(m *scopeproof.Colleague, field string) bool {
	if m == nil || m.Person == "" || t.body.Data == nil {
		return false
	}
	q := policy.Request{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Member: int64(m.MembershipID), At: t.Now,
		Date: t.body.Data.GetArrivalDate(), Menu: "personnel", Action: "verify", State: "VERIFY", Actor: m.Person, Objects: []string{t.body.Object}}
	// 字段为空只核核验动作本身，具体件版由调用方另核。
	if field != "" {
		q.Fields = map[string]string{field: originalPurpose(field)}
	}
	return t.storePermit(m, q, t.body.Store)
}

// originalPurpose 原件查看复用资料矩阵的既有用途，不新增用途值。
func originalPurpose(field string) string {
	if field == "identity.photo" || field == "bank.photo" || field == "registration" || field == "materials" {
		return "original"
	}
	return "read"
}

// entryOriginalPermit 改期核验仅看证件，待到岗代录另须整份当面核对授权才能看卡。
func (t *approvalTicket) entryOriginalPermit(category string) bool {
	d := t.owners.docket
	field := per.OriginalField(category)
	if (d.Stage == "VERIFY" || per.IdentityCategory(category)) && t.verifyPermit(t.me, field) {
		return true
	}
	// 单有现场查验权、单有核验权或本人填写均不得取代完整当面核对权。
	if d.Stage != "ARRIVAL" || d.FillMode != "PROXY" {
		return false
	}
	w, err := t.verifyLoad("inPerson")
	if err != nil {
		return false
	}
	_, ok := w.WitnessRight()
	return ok && (field == "identity.photo" || field == "bank.photo")
}
