// 后台识别在取照片前用持久单据重走前景的账号、绑定、成员、经办和照片授权。
package directory

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"go-wind-admin/pkg/entgo/viewer"
)

// init 注册后台守卫，确保任何后台仓储构造都复用前台照片资格核验。
func init() {
	data.RegisterBackgroundGuard(BackgroundRecognitionGuard)
}

// backgroundIdentity 是后台按原单重建的当前经办身份及团队快照。
type backgroundIdentity struct {
	actor roles.Actor           // 当前账号与成员代次
	team  scopeproof.Team       // 当前权限目录和成员
	me    *scopeproof.Colleague // 当前绑定身份
}

// BackgroundRecognitionGuard 仅复用前台识别守卫和本人入口，任一资格变化即拒绝。
func BackgroundRecognitionGuard(db *ent.Client, engine string) data.RecognitionGuard {
	return func(ctx context.Context, tx *ent.Tx, q data.RecognitionAccess) (data.RecognitionTarget, error) {
		// 固定引擎、数据库与事务是后台守卫必要前提。
		if db == nil || tx == nil || q.Job.Engine != engine {
			return data.RecognitionTarget{}, ErrForbidden
		}
		// 守卫自身重新查询当前单据与权限，失败不领取、不取图。
		target, err := backgroundGuardTarget(ctx, tx, q)
		if err != nil {
			return data.RecognitionTarget{}, ErrForbidden
		}
		return target, nil
	}
}

// backgroundGuardTarget 按当前步骤选择本人入口或当前经办重走前景资格。
func backgroundGuardTarget(ctx context.Context, tx *ent.Tx, q data.RecognitionAccess) (data.RecognitionTarget, error) {
	doc, err := backgroundDocket(ctx, tx, q.Job)
	if err != nil {
		return data.RecognitionTarget{}, ErrForbidden
	}
	// 换卡复用后台身份与原件守卫，另按换卡经办授权核完整工作。
	if doc.Kind == "CARD" {
		return backgroundCardTarget(ctx, tx, doc, q.Job)
	}
	// 只对当前草稿入职稿的本人填写、代录和核验步骤取图。
	switch docketStep(doc).action {
	case "selfFill":
		return backgroundSelfTarget(ctx, tx, doc, q.Job)
	case "proxyFill", "verify":
		return backgroundHandlerTarget(ctx, tx, doc, q)
	}
	return data.RecognitionTarget{}, ErrForbidden
}

// backgroundDocket 只定位当前入职或换卡稿，具体版本和权限由后续同一事务复核。
func backgroundDocket(ctx context.Context, tx *ent.Tx, j per.PhotoRequest) (*ent.HcmPerDocket, error) {
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(j.Tenant), d.BookID(j.Book), d.RevisionID(j.Revision), d.KindIn("ENTRY", "CARD")).Only(ctx)
	if err != nil || doc.CaseID <= 0 || doc.SubjectKey == "" || doc.OwnerMember <= 0 || doc.OwnerBindingID <= 0 || doc.Kind == "ENTRY" && doc.EffectiveOn == nil {
		return nil, ErrForbidden
	}
	return doc, nil
}

// backgroundSelfTarget 复用本人入口的真实表单和账号资格。
func backgroundSelfTarget(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, j per.PhotoRequest) (data.RecognitionTarget, error) {
	target, err := data.BackgroundSelfTarget(ctx, tx, doc, j)
	if err != nil {
		return data.RecognitionTarget{}, ErrForbidden
	}
	return target, nil
}

// backgroundHandlerTarget 以当前经办身份重查目录字段和核验步骤授权。
func backgroundHandlerTarget(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, q data.RecognitionAccess) (data.RecognitionTarget, error) {
	x, err := backgroundSession(ctx, tx, doc)
	if err != nil {
		return data.RecognitionTarget{}, ErrForbidden
	}
	// 用同一前景守卫检查当前经办、步骤和照片字段授权。
	t, err := backgroundTicket(x, doc, q.Job)
	if err != nil || !t.recognitionAllowed(q) {
		return data.RecognitionTarget{}, ErrForbidden
	}
	// 只按当前照片版重建目标，写入实际经办账号代次。
	target, err := t.comparison(ctx, tx, q.Job)
	if err != nil {
		return data.RecognitionTarget{}, ErrForbidden
	}
	target.Epoch = x.Actor.Epoch
	return target, nil
}

// backgroundSession 按原单当前经办重建只在本事务内使用的权限会话。
func backgroundSession(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) (*workSession, error) {
	p, err := backgroundHandlerIdentity(ctx, tx, doc)
	if err != nil {
		return nil, ErrForbidden
	}
	now := time.Now().UTC()
	return &workSession{ctx: viewer.NewSystemViewerContext(ctx),
		Editor: roles.Editor{Actor: p.actor, Tx: tx, AccountSnapshot: roles.AccountSnapshot{Now: now}}, team: p.team, me: p.me}, nil
}

// backgroundHandlerIdentity 复核当前经办账号、唯一绑定、有效成员和账号代次。
func backgroundHandlerIdentity(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) (backgroundIdentity, error) {
	binding, err := tx.HcmPersonBinding.Get(ctx, doc.OwnerBindingID)
	if err != nil || binding.UserID <= 0 || binding.PersonKey == "" {
		return backgroundIdentity{}, ErrForbidden
	}
	// 当前代次以账号真实最新代次为准，旧代次不能继续取图。
	epoch, err := tx.HcmAccountEpoch.Get(ctx, binding.UserID)
	if err != nil || epoch.Version <= 0 {
		return backgroundIdentity{}, ErrForbidden
	}
	actor := roles.Actor{TenantID: uint32(doc.TenantID), BookID: doc.BookID, UserID: uint32(binding.UserID), MembershipID: uint32(doc.OwnerMember), Epoch: epoch.Version}
	now := time.Now().UTC()
	// 统一身份快照复核正常账号、有效成员和唯一当前绑定。
	team, err := scopeproof.TeamAt(ctx, tx.Client(), scopeproof.Key{TenantID: actor.TenantID, BookID: actor.BookID, UserID: actor.UserID, MembershipID: actor.MembershipID, Epoch: actor.Epoch, At: now})
	if err != nil {
		return backgroundIdentity{}, ErrForbidden
	}
	me := team.Members[actor.MembershipID]
	if me == nil || me.UserID != actor.UserID || me.BindingID != binding.ID || me.Person != binding.PersonKey {
		return backgroundIdentity{}, ErrForbidden
	}
	return backgroundIdentity{actor: actor, team: team, me: me}, nil
}

// backgroundTicket 装载当前草稿修订和与前台相同的字段矩阵，不接收页面进度。
func backgroundTicket(x *workSession, doc *ent.HcmPerDocket, j per.PhotoRequest) (*approvalTicket, error) {
	caseRow, rev, err := backgroundCaseRevision(x, doc, j)
	if err != nil {
		return nil, ErrForbidden
	}
	// 请求载荷必须属于同一审批主干和当前草稿。
	body, err := backgroundPayload(rev)
	if err != nil {
		return nil, ErrForbidden
	}
	owners, err := x.caseOwners(map[int64]*ent.HcmCase{caseRow.ID: caseRow})
	if err != nil || owners[caseRow.ID] == nil || owners[caseRow.ID].docket.ID != doc.ID || owners[caseRow.ID].docket.RevisionID != rev.ID {
		return nil, ErrForbidden
	}
	t := &approvalTicket{ticket: &ticket{workSession: x, record: caseRow, row: rev}, owners: owners[caseRow.ID], body: body}
	if err := backgroundTicketFields(x, t, doc); err != nil {
		return nil, ErrForbidden
	}
	return t, nil
}

// backgroundCaseRevision 按原单、当前修订和草稿状态定位唯一审批单据。
func backgroundCaseRevision(x *workSession, doc *ent.HcmPerDocket, j per.PhotoRequest) (*ent.HcmCase, *ent.HcmRevision, error) {
	caseRow, err := x.Tx.HcmCase.Query().Where(c.TenantID(doc.TenantID), c.BookID(doc.BookID), c.ID(doc.CaseID), c.BusinessCode("PER")).Only(x.ctx)
	if err != nil {
		return nil, nil, ErrForbidden
	}
	rev, err := x.Tx.HcmRevision.Query().Where(r.TenantID(doc.TenantID), r.BookID(doc.BookID), r.ID(j.Revision), r.CaseID(doc.CaseID),
		r.FormKey("entry"), r.FormVersion("1"), r.ApprovalState("DRAFT"), r.RevisionNo(caseRow.CurrentNo)).Only(x.ctx)
	if err != nil || rev.SubjectKey == nil {
		return nil, nil, ErrForbidden
	}
	return caseRow, rev, nil
}

// backgroundPayload 解出与前景相同的审批载荷并核对主体一致。
func backgroundPayload(rev *ent.HcmRevision) (approvalPayload, error) {
	var body approvalPayload
	if json.Unmarshal(rev.Payload, &body) != nil || body.Data == nil || body.Store == "" || body.Object == "" || body.Owner == "" || rev.SubjectKey == nil || *rev.SubjectKey != body.Store {
		return approvalPayload{}, ErrForbidden
	}
	return body, nil
}

// backgroundTicketFields 对齐前台字段矩阵和人员别名，不改变授权原件。
func backgroundTicketFields(x *workSession, t *approvalTicket, doc *ent.HcmPerDocket) error {
	aliases, err := x.approvalAliases()
	if err != nil {
		return err
	}
	fields, err := perstore.LoadFieldVersions(x.ctx, x.Tx.Client(), doc.TenantID, []string{doc.CompanyKey})
	if err != nil {
		return err
	}
	fv, ok := fields.Resolve(doc.CompanyKey, doc.OrgID)
	if !ok {
		return ErrForbidden
	}
	// 对齐前台别名和当前字段矩阵后再复用同一照片授权。
	t.aliases = aliases
	t.pool = &personnelTaskPool{poolDocuments: poolDocuments{fields: fv}, docket: doc}
	return nil
}
