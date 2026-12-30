// 核验原件与审批原件共用原单、仓储和锁，只按核验职责和当前经办重建定位。
package directory

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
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
	purpose := "VERIFY"
	if t.archivedOwner(d) {
		purpose = "DETAIL"
	} else if t.me == nil || !t.verifyDocketStage(d) {
		return per.ViewRoute{}, ErrForbidden
	}

	set, err := data.VerifyOriginal(d, asset, edition)
	if err != nil || len(set.Files) != 1 || !t.entryOriginalPermit(set.Files[0].Category) {
		return per.ViewRoute{}, ErrForbidden
	}
	return per.ViewRoute{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, User: int64(t.Actor.UserID),
		Binding: t.me.BindingID, Case: d.CaseID, Revision: d.RevisionID, OwnerEpoch: d.OwnerEpoch, Purpose: purpose}, nil
}

// verifyDocketStage 原件只供当前经办重核或到岗查验，待本人补录时收回。
func (t *approvalTicket) verifyDocketStage(d *ent.HcmPerDocket) bool {
	if data.ArrivalRecheckStage(d.Stage) {
		return true
	}
	return (t.verificationStep(d) == "VERIFY" || t.activeProxy(d)) && int64(t.me.MembershipID) == d.OwnerMember && t.me.BindingID == d.OwnerBindingID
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
	if (r.Purpose != "VERIFY" && r.Purpose != "DETAIL") || r.Tenant != int64(actor.TenantID) || r.Book != actor.BookID || r.User != int64(actor.UserID) {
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
	// 原件每次读取都要复查当前稿和领取人，不能沿用旧经办的资格。
	t := rows[0]
	d := t.owners.docket
	allowed := t.me != nil && (r.Purpose == "VERIFY" && t.verifyDocketStage(d) || r.Purpose == "DETAIL" && t.archivedOwner(d))
	if t.me == nil || d.RevisionID != r.Revision || d.OwnerEpoch != r.OwnerEpoch || t.me.BindingID != r.Binding ||
		int64(t.Actor.UserID) != r.User || !allowed {
		return nil, nil, ErrForbidden
	}

	return t, d, nil
}

// attachmentPermit 只在当前核验步骤按门店资料矩阵和同一份授权整体核验，不能拼接授权。
func (x *VerifyWork) attachmentPermit(fields map[string]string) bool {
	t, m := x.t, x.t.me
	if t.verificationStep(x.Doc) != "VERIFY" || len(fields) == 0 {
		return false
	}
	// 每个资料叶子都受本单当前门店版本约束。
	for key := range fields {
		if !x.Fields.Matrix.Allows("verify", key, false) {
			return false
		}
	}
	q := policy.Request{Tenant: int64(t.Actor.TenantID), Book: t.Actor.BookID, Member: int64(m.MembershipID), At: t.Now,
		Date: t.body.Data.GetArrivalDate(), Menu: "personnel", Action: "verify", State: "VERIFY", Actor: m.Person,
		Objects: []string{t.body.Object}, Fields: fields}
	return t.storePermit(m, q, t.body.Store)
}

// entryOriginalPermit 改期核验仅看证件，待到岗代录另须整份当面核对授权才能看卡。
func (t *approvalTicket) entryOriginalPermit(category string) bool {
	d := t.owners.docket
	// 已办原单只能走详情回看，不得作为核验依据。
	if t.archivedOwner(d) {
		w, err := t.reviewWork()
		return err == nil && (per.IdentityCategory(category) || category == "BANK_CARD") && w.archiveField(per.OriginalField(category))
	}
	// 归类由服务端按已绑定的原件确定，核验路由和仓储锁内均执行。
	if t.activeProxy(d) && t.proxyOriginal(category) {
		return true
	}
	if t.verificationStep(d) != "VERIFY" && !data.ArrivalRecheckStage(d.Stage) {
		return false
	}
	return t.currentOriginalPermit(category)
}

// currentOriginalPermit 活跃单按本次办理用途校验，已经结束的原单不得走此路径。
func (t *approvalTicket) currentOriginalPermit(category string) bool {
	d := t.owners.docket
	if fields := per.AttachmentFields(category); fields != nil {
		w, err := t.verifyLoad("verify")
		return err == nil && w.attachmentPermit(fields)
	}
	field := per.OriginalField(category)
	// 改期重核与到岗执行分别授权，不能要求核验人员同时具备到岗执行权。
	if (t.verificationStep(d) == "VERIFY" || per.IdentityCategory(category)) && t.verifyFieldPermit(t.me, field, verifyItemPurpose(field), "VERIFY") {
		return true
	}
	if per.IdentityCategory(category) && t.arrivalIdentityPermit(field) {
		return true
	}
	return t.witnessOriginalPermit(field)
}

// witnessOriginalPermit 代录或重开后仍需当面核对时，独立检查当面核对权。
func (t *approvalTicket) witnessOriginalPermit(field string) bool {
	d := t.owners.docket
	// 单有现场查验权、单有核验权或本人填写均不得取代完整当面核对权。
	if d.Stage != "ARRIVAL" || !perstore.EntryConfirmationAllowed(t.ctx, t.Tx, d) {
		return false
	}
	w, err := t.verifyLoad("inPerson")
	if err != nil {
		return false
	}
	_, ok := w.WitnessRight()
	return ok && (field == "identity.photo" || field == "bank.photo")
}

// arrivalIdentityPermit 待执行且没有改期在审时，按到岗职责开放本单证件照。
func (t *approvalTicket) arrivalIdentityPermit(field string) bool {
	doc, exec := t.owners.docket, t.execution
	if !data.ArrivalWindow(doc.Stage, "INSPECT") || exec == nil || exec.State != "READY" {
		return false
	}
	// 改期审批中的原链接失效，不能用原执行代继续读取。
	pending, err := t.Tx.HcmPerDocket.Query().Where(d.TenantID(doc.TenantID), d.BookID(doc.BookID), d.RootCaseID(doc.CaseID),
		d.Kind("ENTRY_DATE"), d.StageIn("SUBMIT", "PENDING", "APPROVING")).Exist(t.ctx)
	if err != nil || pending {
		return false
	}
	// 到岗回避员工本人，不能把兼有亲验权限的原经办当成员工本人。
	q := t.approvalRequest(t.me, "execute", "execute", "READY")
	q.Fields = map[string]string{field: verifyItemPurpose(field)}
	return t.storePermit(t.me, q, t.body.Store)
}

// activeProxy 仅限本单现经办代录，不从原件定位推断审批或到岗权限。
func (t *approvalTicket) activeProxy(d *ent.HcmPerDocket) bool {
	return d.FillMode == "PROXY" && t.currentOwner() && t.pool != nil && t.handlerPermit(t.me, "proxyFill", d.Stage)
}

// proxyOriginal 对每项混合内容核对同一代录授权，禁止拼接。
func (t *approvalTicket) proxyOriginal(category string) bool {
	d := t.owners.docket
	fields := per.AttachmentFields(category)
	if fields == nil {
		fields = map[string]string{per.OriginalField(category): "original"}
	}
	for k := range fields {
		if !t.pool.fields.Matrix.Allows("proxyFill", k, false) {
			return false
		}
	}
	q := t.approvalRequest(t.me, "proxyFill", "", d.Stage)
	q.Flow, q.Fields = "", fields
	return t.storePermit(t.me, q, t.body.Store)
}

// proxyFiles 使用当前槽位列出每份原件，包括仍待补另一面的身份证。
func (x *VerifyWork) proxyFiles(c data.FormContent) []per.Original {
	var out []per.Original
	for _, file := range c.CurrentOriginals() {
		if x.t.activeProxy(x.Doc) && x.t.proxyOriginal(file.Category) {
			out = append(out, file)
		}
	}
	return out
}
