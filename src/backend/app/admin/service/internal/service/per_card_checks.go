// 核对结论由锁内当前资料、完整授权和逐件核看重建，不从页面自报已看或已核。
package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	sc "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	hr "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// cardChecks 由真实资料会话、当前授权和逐件核看提供核对结论与证据。
type cardChecks struct {
	session *directory.ProfileSession // 当前核对事务
	target  directory.ProfileTarget   // 本次人员
	store   data.SecretRepo           // 本企业资料仓储
	command int64                     // 本次确认命令
	verdict cardVerdict               // 人工核对结论
	view    directory.CardView        // 本次已核看的原件定位
	hasView bool                      // 是否取得本代原件
	checker per.ProfileGrant          // 本次重算的核对授权
	viewed  bool                      // 本人已完成本版原照展示
}

// cardVerdict 核对人对本版照片的人工判断，不包含授权或已看结论。
type cardVerdict struct {
	recognition    string // 识别结论
	explanation    string // 异常说明
	otherOwner     bool   // 确认非本人
	ownerConfirmed bool   // 已确认持卡人
}

// cardPayload 提交时冻结的版本与范围，用于核看后重算比对。
type cardPayload struct {
	CardUID    string           `json:"card"`        // 新整卡密文
	ReasonUID  string           `json:"reason"`      // 原因密文
	Basis      string           `json:"basis"`       // 冻结依据摘要
	ScopeBasis string           `json:"scope_basis"` // 范围摘要
	Profile    string           `json:"profile"`     // 整卡现值摘要
	Works      []int64          `json:"works"`       // 在职工作集
	Name       string           `json:"name"`        // 已核姓名
	Subject    string           `json:"subject"`     // 已核自然人
	Photo      int64            `json:"photo"`       // 本人原件
	Edition    int64            `json:"edition"`     // 原件版本
	Submitter  per.ProfileGrant `json:"submitter"`   // 提交人授权
}

// cardNow 当前重算的完整范围、现值与姓名，与提交时冻结版本逐项比对。
type cardNow struct {
	person    *ent.HcmPerPerson       // 当前档案
	works     []directory.ProfileWork // 全部在职工作
	subject   string                  // 当前主体
	name      string                  // 当前姓名
	maker     string                  // 提交人自然人
	edition   int64                   // 当前原照版本
	scope     ProfileContext          // 当前提交人范围
	submitter per.ProfileGrant        // 当前提交人授权
	combined  string                  // 当前完整依据摘要
	sent      bool                    // 已有冻结入职
}

// ReadCard 按当前来源核实原授权、本人、工作集、逐件展示和人工结论。
func (c *cardChecks) ReadCard(ctx context.Context, tx *ent.Tx, key CardReviewKey) (CardCheck, error) {
	row, err := c.review(ctx, tx, key)
	if err != nil {
		return CardCheck{}, err
	}
	payload, err := c.payload(ctx, tx, key.Revision)
	if err != nil {
		return CardCheck{}, err
	}
	now, err := c.current(ctx, tx, row, payload)
	if err != nil {
		return CardCheck{}, err
	}
	if c.checker, err = c.checkerGrant(ctx, tx, key, now); err != nil {
		return CardCheck{}, err
	}
	c.viewed = c.loadView(ctx, tx, key)
	return c.decision(row, payload, now), nil
}

// review 原申请必须是本代仍待核的换卡行。
func (c *cardChecks) review(ctx context.Context, tx *ent.Tx, key CardReviewKey) (*ent.HcmPerReview, error) {
	row, err := tx.HcmPerReview.Query().Where(rv.ID(key.Review), rv.TenantID(key.Tenant), rv.BookID(key.Book),
		rv.RevisionID(key.Revision), rv.Kind("CARD"), rv.State("PENDING"), rv.Generation(key.Generation)).Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// payload 修订正文只带受控定位和冻结摘要。
func (c *cardChecks) payload(ctx context.Context, tx *ent.Tx, revision int64) (cardPayload, error) {
	row, err := tx.HcmRevision.Query().Where(hr.ID(revision)).Only(ctx)
	if err != nil {
		return cardPayload{}, roles.ErrConflict
	}
	var p cardPayload
	if err = json.Unmarshal(row.Payload, &p); err != nil || p.Photo <= 0 || p.Edition <= 0 || p.Basis == "" {
		return cardPayload{}, roles.ErrConflict
	}
	return p, nil
}

// current 以当前锁内资料和提交人当前授权重建取证范围。
func (c *cardChecks) current(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, payload cardPayload) (cardNow, error) {
	person, works, err := c.subject(ctx)
	if err != nil {
		return cardNow{}, err
	}
	now := cardNow{person: person, works: works, subject: person.PersonKey, name: person.DisplayName, maker: row.ActorKey}
	now.edition, _ = cardPhoto(ctx, tx, person, payload.Photo)
	aliases, err := c.session.Aliases()
	if err != nil {
		return cardNow{}, err
	}
	now.sent, err = c.session.EntrySubmitted(person.ID, person.PersonKey)
	if err != nil {
		return cardNow{}, err
	}
	grants, err := c.session.MemberGrants(row.MemberID, directory.GrantScope{Action: "requestCard",
		Subject: person.PersonKey, Works: works, Fields: profileFields("CARD")})
	if err != nil {
		return cardNow{}, err
	}
	current, err := currentCardProfile(ctx, tx, c.session, person.ID)
	if err != nil {
		return cardNow{}, err
	}
	now.submitter = firstProfileGrant(grants, "requestCard", profileWorkIDs(works))
	now.scope = ProfileContext{Tenant: row.TenantID, Book: row.BookID, Revision: row.RevisionID, Subject: person.PersonKey,
		Works: profileWorkIDs(works), Submitter: now.submitter, Aliases: aliases, EntrySubmitted: now.sent,
		Basis: profileDigest(person.ID, works, grants), Profile: profileDigest(current.ProfileID, current.Edition, current.Secret)}
	now.combined = profileDigest(now.scope.Basis, now.scope.Profile, now.submitter.Authority)
	return now, nil
}

// subject 当前人员与全部在职工作必须在同一企业。
func (c *cardChecks) subject(ctx context.Context) (*ent.HcmPerPerson, []directory.ProfileWork, error) {
	works, err := c.session.Works(c.target.Person, c.session.Now())
	if err != nil {
		return nil, nil, err
	}
	person, err := c.session.Person(c.target.Person)
	if err != nil || person.TenantID != int64(c.session.Operator().Actor.TenantID) {
		return nil, nil, roles.ErrNotFound
	}
	return person, works, nil
}

// currentCardProfile 读取采用前仍在用的整卡版本，首卡按空值处理。
func currentCardProfile(ctx context.Context, tx *ent.Tx, session *directory.ProfileSession, person int64) (data.CardCurrent, error) {
	row, err := data.CurrentCard(ctx, tx.Client(), data.CardQuery{Tenant: int64(session.Operator().Actor.TenantID), Person: person, At: session.Now()})
	if err != nil && !errors.Is(err, roles.ErrNotFound) {
		return data.CardCurrent{}, err
	}
	return row, nil
}

// checkerGrant 当前仍须持有池行对应的完整核对授权，失权只按重派处理。
func (c *cardChecks) checkerGrant(ctx context.Context, tx *ent.Tx, key CardReviewKey, now cardNow) (per.ProfileGrant, error) {
	poolRow, err := tx.HcmPerTaskPool.Query().Where(hcmpertaskpool.ID(key.Pool), hcmpertaskpool.TenantID(key.Tenant),
		hcmpertaskpool.BookID(key.Book), hcmpertaskpool.ReviewID(key.Review), hcmpertaskpool.Generation(key.Generation),
		hcmpertaskpool.MemberID(key.Member), hcmpertaskpool.BindingID(key.Binding), hcmpertaskpool.ActorKey(key.Actor),
		hcmpertaskpool.ClosedAtIsNil()).Only(ctx)
	if err != nil {
		return per.ProfileGrant{}, roles.ErrForbidden
	}
	grants, err := c.session.CheckCardGrants(now.maker, now.subject, now.works)
	if err != nil {
		return per.ProfileGrant{}, err
	}
	return pickCardGrant(grants, key, poolRow.SourceKey, profileWorkIDs(now.works)), nil
}

// pickCardGrant 取当前仍覆盖全部工作的单一来源，失权保留身份供重评换代。
func pickCardGrant(grants []per.ProfileGrant, key CardReviewKey, source string, works []int64) per.ProfileGrant {
	for _, g := range grants {
		if g.Action == "checkCard" && g.Member == key.Member && g.Binding == key.Binding && g.Actor == key.Actor &&
			g.Principal == key.Principal && g.Authority == source && g.Covers("checkCard", works) {
			return g
		}
	}
	return per.ProfileGrant{Action: "checkCard", Actor: key.Actor, Principal: key.Principal, Member: key.Member,
		Binding: key.Binding, Epoch: 1, Authority: source}
}

// loadView 只认本代同一来源行并复核本人是否看过原照。
func (c *cardChecks) loadView(ctx context.Context, tx *ent.Tx, key CardReviewKey) bool {
	store := c.store
	store.Session = c.session.Operator().Actor
	view, err := directory.LoadCardView(ctx, tx.Client(), store, directory.CardViewQuery{Operator: c.session.Operator(), Review: key.Review})
	if err != nil || view.Generation != key.Generation || view.Pool != key.Pool || view.Member != key.Member ||
		view.Binding != key.Binding || view.Actor != key.Actor {
		return false
	}
	c.view, c.hasView = view, true
	return view.RequireViewed(ctx, tx) == nil
}

// decision 组装冻结版本、当前版本和人工结论，审核决定仍由 Next 判定。
func (c *cardChecks) decision(row *ent.HcmPerReview, payload cardPayload, now cardNow) CardCheck {
	frozen, current := cardScopes(row, payload, now)
	return CardCheck{
		Frozen:  CardBasis{Scope: frozen, Name: payload.Name, Photo: payload.Photo, Edition: payload.Edition, Pending: true},
		Current: CardBasis{Scope: current, Name: now.name, Photo: payload.Photo, Edition: now.edition, Pending: true},
		Checker: c.checker, PhotoViewed: c.viewed, Recognition: c.verdict.recognition, Explanation: c.verdict.explanation,
		OtherOwner: c.verdict.otherOwner, OwnerConfirmed: c.verdict.ownerConfirmed,
	}
}

// cardScopes 内容未变时冻结摘要与当前一致，任何变化都使当前摘要不同。
func cardScopes(row *ent.HcmPerReview, payload cardPayload, now cardNow) (ProfileContext, ProfileContext) {
	frozen, current := now.scope, now.scope
	frozen.Submitter, frozen.Works, frozen.Profile, frozen.Subject, frozen.Basis = payload.Submitter, payload.Works,
		payload.Profile, payload.Subject, row.BasisDigest
	if sameCardSubmission(payload, now) {
		current.Basis = row.BasisDigest
	} else {
		current.Basis = changedCardBasis(row.BasisDigest, now.combined)
	}
	return frozen, current
}

// sameCardSubmission 冻结提交、范围、整卡、姓名、原照和提交人必须全部一致。
func sameCardSubmission(payload cardPayload, now cardNow) bool {
	return payload.Basis == now.combined && payload.ScopeBasis == now.scope.Basis && payload.Profile == now.scope.Profile &&
		payload.Subject == now.subject && payload.Name == now.name && payload.Edition == now.edition &&
		per.SameProfileWorks(payload.Works, profileWorkIDs(now.works)) && payload.Submitter.SameAuthority(now.submitter) &&
		!now.sent && now.scope.allows("requestCard")
}

// changedCardBasis 变化后当前摘要不能与冻结摘要相同，确保进入失效判断。
func changedCardBasis(frozen, now string) string {
	if now != frozen {
		return now
	}
	return profileDigest(frozen, "changed")
}

// StampCard 只为本轮实际已展示的原照签发核看证据。
func (c *cardChecks) StampCard(ctx context.Context, tx *ent.Tx, key CardReviewKey) (int64, error) {
	if !c.hasView || c.view.Photo <= 0 || c.view.Edition <= 0 {
		return 0, roles.ErrConflict
	}
	if err := c.view.RequireViewed(ctx, tx); err != nil {
		return 0, roles.ErrConflict
	}
	raw, err := json.Marshal(map[string]any{"review": key.Review, "generation": key.Generation, "pool": key.Pool,
		"revision": key.Revision, "photo": c.view.Photo, "edition": c.view.Edition})
	if err != nil {
		return 0, roles.ErrConflict
	}
	b := tx.HcmPerEvidence.Create().SetTenantID(key.Tenant).SetBookID(key.Book).SetRevisionID(key.Revision).
		SetCommandID(c.command).SetMemberID(key.Member).SetBindingID(key.Binding).SetActorKey(key.Actor).
		SetEventKey(fmt.Sprintf("card/%d/%d", key.Review, key.Generation)).SetEdition(int64(key.Generation)).
		SetBasis(raw).SetDigest(fmt.Sprintf("%x", sha256.Sum256(raw)))
	if key.Principal != "" {
		b.SetPrincipalKey(key.Principal)
	}
	row, err := b.Save(ctx)
	if err != nil {
		return 0, roles.ErrConflict
	}
	return row.ID, nil
}

// RevokeCard 关闭该代全部核看资格，余下开放来源必须整笔回滚。
func (c *cardChecks) RevokeCard(ctx context.Context, tx *ent.Tx, key CardReviewKey) error {
	if key.Tenant <= 0 || key.Book <= 0 || key.Review <= 0 || key.Generation <= 0 || key.Revision <= 0 {
		return roles.ErrConflict
	}
	ok, err := tx.HcmPerReview.Query().Where(rv.ID(key.Review), rv.TenantID(key.Tenant), rv.BookID(key.Book),
		rv.RevisionID(key.Revision), rv.Kind("CARD"), rv.Generation(key.Generation)).Exist(ctx)
	if err != nil || !ok {
		return roles.ErrConflict
	}
	open, err := tx.HcmPerTaskPool.Query().Where(hcmpertaskpool.ReviewID(key.Review), hcmpertaskpool.Generation(key.Generation),
		hcmpertaskpool.ClosedAtIsNil()).Exist(ctx)
	if err != nil || open {
		return roles.ErrConflict
	}
	return nil
}

// cardSecret 采用的新整卡密文必须仍属于本单提交命令。
func (c *cardChecks) cardSecret(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, payload cardPayload) (int64, error) {
	if payload.CardUID == "" {
		return 0, roles.ErrConflict
	}
	secret, err := tx.HcmPerSecret.Query().Where(sc.TenantID(row.TenantID), sc.PersonID(c.target.Person), sc.Item("CARD"),
		sc.UID(payload.CardUID), sc.CommandID(row.CommandID), sc.CipherNotNil(), sc.PurgedAtIsNil(), sc.EraseState("OPEN")).Only(ctx)
	if err != nil {
		return 0, roles.ErrConflict
	}
	return secret.ID, nil
}
