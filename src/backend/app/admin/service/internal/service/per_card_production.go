// 换卡生产适配把锁内授权、整卡密封和待核下发接到既有规则服务。
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// cardProduction 只在当前事务保存非敏感状态，不跨请求复用。
type cardProduction struct {
	session    *directory.ProfileSession // 统一事务和授权适配
	target     directory.ProfileTarget   // 本次人员
	storeRepo  data.SecretRepo           // 平台注入的资料仓储
	command    *ent.HcmCommand           // 本次受理命令
	workIDs    []int64                   // 锁内全部在职工作
	employment int64                     // 换卡来源原单所属工作，与公司、主店取自同一项。
	company    string                    // 主职公司
	org        int64                     // 主职门店号
	tenant     int64                     // 企业
	expected   string                    // 页面预取的依据版本
	checkers   []per.ProfileGrant        // 回避筛选待核来源
	secret     int64                     // 锁内在用整卡的密文，没有在用卡时为零
	basis      string                    // 本次范围版本
	reply      *api.CardSubmitReply      // 已脱敏回执
}

// LockCard 锁内重算整卡、本人、照片和待核状态，不从请求接受已核准结论。
func (r *cardProduction) LockCard(ctx context.Context, tx *ent.Tx, photo int64) (CardBasis, error) {
	if r.session == nil || r.target.Person <= 0 || photo < 0 {
		return CardBasis{}, roles.ErrInvalid
	}
	// 只有受理命令才持锁，预取依据只读同一事务。
	if err := r.lockCard(ctx, tx); err != nil {
		return CardBasis{}, err
	}
	person, works, err := r.cardSubject(ctx)
	if err != nil {
		return CardBasis{}, err
	}
	scope, err := r.cardScope(ctx, tx, person, works)
	if err != nil {
		return CardBasis{}, err
	}
	// 照片版本和在办状态同事务回查，请求里的值只作定位。
	edition, pending, err := r.cardState(ctx, tx, person, photo)
	if err != nil {
		return CardBasis{}, err
	}
	return CardBasis{Scope: scope, Name: person.DisplayName, Photo: photo, Edition: edition, Pending: pending}, nil
}

// lockCard 受理命令锁本人，只读预取不持写锁。
func (r *cardProduction) lockCard(ctx context.Context, tx *ent.Tx) error {
	if r.command == nil {
		return nil
	}
	return r.session.Operator().Lock(ctx, tx, 0, []int64{r.target.Person})
}

// cardState 回读照片版本和是否已有在办换卡。
func (r *cardProduction) cardState(ctx context.Context, tx *ent.Tx, person *ent.HcmPerPerson, photo int64) (int64, bool, error) {
	edition, err := cardEdition(ctx, tx, person, photo)
	if err != nil {
		return 0, false, err
	}
	pending, err := cardPending(ctx, tx, person.ID)
	return edition, pending, err
}

// cardSubject 读取本人和全部在职工作，跨企业一律视为不存在。
func (r *cardProduction) cardSubject(ctx context.Context) (*ent.HcmPerPerson, []directory.ProfileWork, error) {
	works, err := r.session.Works(r.target.Person, r.session.Now())
	if err != nil {
		return nil, nil, err
	}
	person, err := r.session.Person(r.target.Person)
	if err != nil || person.TenantID != int64(r.session.Operator().Actor.TenantID) {
		return nil, nil, roles.ErrNotFound
	}
	return person, works, nil
}

// cardEdition 未带照片时按零版本处理，其余只认本人在用原件。
func cardEdition(ctx context.Context, tx *ent.Tx, person *ent.HcmPerPerson, photo int64) (int64, error) {
	if photo <= 0 {
		return 0, nil
	}
	return cardPhoto(ctx, tx, person, photo)
}

// cardScope 装配人员主体、完整授权、现值摘要和在办状态。
func (r *cardProduction) cardScope(ctx context.Context, tx *ent.Tx, person *ent.HcmPerPerson, works []directory.ProfileWork) (ProfileContext, error) {
	// 现值按业务日取唯一在用版本，缺失按首卡处理。
	f, err := r.cardFacts(ctx, tx, person, works)
	if err != nil {
		return ProfileContext{}, err
	}
	r.secret = f.current.Secret
	scope := ProfileContext{Tenant: person.TenantID, Book: r.session.Operator().Actor.BookID, Subject: person.PersonKey, Works: f.ids,
		Submitter: f.submitter, Aliases: f.aliases, EntrySubmitted: f.sent, Basis: profileDigest(person.ID, works, f.grants),
		Profile: profileDigest(f.current.ProfileID, f.current.Edition, f.current.Secret)}
	if !scope.allows("requestCard") {
		return ProfileContext{}, roles.ErrForbidden
	}
	if err = r.bindScope(scope, person, works, f.submitter); err != nil {
		return ProfileContext{}, err
	}
	return scope, nil
}

// cardFacts 一次取齐授权、别名、冻结入职和现值。
type cardFacts struct {
	grants    []per.ProfileGrant // 全部办理授权
	ids       []int64            // 覆盖的工作
	submitter per.ProfileGrant   // 实际办理人
	aliases   map[string]string  // 本人别名
	sent      bool               // 已有冻结入职
	current   data.CardCurrent   // 在用整卡
}

// cardFacts 别名、冻结入职和现值都属于同一把锁内的排他条件。
func (r *cardProduction) cardFacts(ctx context.Context, tx *ent.Tx, person *ent.HcmPerPerson, works []directory.ProfileWork) (cardFacts, error) {
	grants, err := r.session.Grants("requestCard", person.PersonKey, works, profileFields("CARD"))
	if err != nil {
		return cardFacts{}, err
	}
	f := cardFacts{grants: grants, ids: profileWorkIDs(works), submitter: firstProfileGrant(grants, "requestCard", profileWorkIDs(works))}
	if f.aliases, err = r.session.Aliases(); err != nil {
		return cardFacts{}, err
	}
	if f.sent, err = r.session.EntrySubmitted(person.ID, person.PersonKey); err != nil {
		return cardFacts{}, err
	}
	f.current, err = currentCardRef(ctx, tx, person, r.session.Now())
	return f, err
}

// bindScope 冻结本次范围版本并按回避规则列出待核来源。
func (r *cardProduction) bindScope(scope ProfileContext, person *ent.HcmPerPerson, works []directory.ProfileWork, submitter per.ProfileGrant) error {
	r.workIDs, r.basis, r.tenant = scope.Works, profileDigest(scope.Basis, scope.Profile, submitter.Authority), scope.Tenant
	r.employment = works[0].Use.Work
	r.company, r.org = works[0].Use.Company, cardOrg(works[0].Store)
	// 回执版本不一致时只允许重新预览，不能沿用旧依据。
	if r.expected != "" && r.expected != r.basis {
		return roles.ErrConflict
	}
	// 待核来源按团队逐一复算，本人和经办都被排除。
	var err error
	r.checkers, err = r.session.CardCheckers(person.PersonKey, submitter.Actor, works)
	return err
}

// cardOrg 门店稳定号即门店标识，解析失败时按缺省门店处理。
func cardOrg(store string) int64 {
	v, err := strconv.ParseInt(store, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// currentCardRef 首卡按空值处理，其余读取错误一律失败。
func currentCardRef(ctx context.Context, tx *ent.Tx, person *ent.HcmPerPerson, now time.Time) (data.CardCurrent, error) {
	row, err := data.CurrentCard(ctx, tx.Client(), data.CardQuery{Tenant: person.TenantID, Person: person.ID, At: now})
	if errors.Is(err, roles.ErrNotFound) {
		return data.CardCurrent{}, nil
	}
	return row, err
}

// cardDraftInput 正式上传草稿提交所需的已锁输入。
type cardDraftInput struct {
	k     CardBasis
	in    CardChange
	draft data.MaterialDraft
	photo per.Original
}

// cardSealInput 换卡草稿密封所需的整卡、原因、原照与姓名。
type cardSealInput struct {
	in    CardChange
	draft data.MaterialDraft
	name  string
}

// SubmitCard 同一事务密封整卡与原因、建立待核修订并按回避下发候选。
func (r *cardProduction) SubmitCard(ctx context.Context, tx *ent.Tx, k CardBasis, in CardChange) error {
	if err := r.submittable(ctx, tx, k, in.Number); err != nil {
		return err
	}
	// 先找正式上传的换卡草稿，旧入职原件只走兼容路径。
	draft, photo, err := r.findDraft(ctx, tx, k)
	if err != nil {
		return err
	}
	if draft == nil {
		return r.submitLegacyCard(ctx, tx, k, in)
	}
	return r.submitDraftCard(ctx, tx, cardDraftInput{k: k, in: in, draft: *draft, photo: photo})
}

// submittable 在建立修订和密封之前排除缺少核对人和号码没有变化的申请。
func (r *cardProduction) submittable(ctx context.Context, tx *ent.Tx, k CardBasis, number string) error {
	if r.command == nil || len(r.workIDs) == 0 {
		return roles.ErrConflict
	}
	// 局部来源、本人和经办都不能核对这张卡。
	if !slices.ContainsFunc(r.checkers, func(g per.ProfileGrant) bool { return k.Scope.independent(g, "checkCard") }) {
		return data.ErrCardChecker
	}
	// 页面只有后四位，新卡号和在用卡号相同由这里拦下。
	return r.storeRepo.RequireNewNumber(ctx, tx, data.NewNumber{Tenant: r.tenant, Secret: r.secret, Number: number})
}

// findDraft 按当前提交人、依据和原照版本定位已归单草稿。
func (r *cardProduction) findDraft(ctx context.Context, tx *ent.Tx, k CardBasis) (*data.MaterialDraft, per.Original, error) {
	operator := r.session.Operator()
	// 只查同一经办和本次依据下的正式上传来源单据。
	return data.FindCardDraft(ctx, tx, data.CardDraftQuery{Tenant: r.tenant, Book: operator.Actor.BookID, Person: r.target.Person,
		Subject: k.Scope.Subject, OwnerMember: int64(operator.Actor.MembershipID), OwnerBinding: operator.Binding, Basis: r.basis, Photo: k.Photo, Edition: k.Edition})
}

// submitDraftCard 在已归单草稿上补齐密封值、识别依据和新代待核。
func (r *cardProduction) submitDraftCard(ctx context.Context, tx *ent.Tx, q cardDraftInput) error {
	operator := r.session.Operator()
	// 整卡、原因和姓名对照值同原单密封。
	refs, name, err := r.sealDraft(ctx, tx, cardSealInput{in: q.in, draft: q.draft, name: q.k.Name})
	if err != nil {
		return err
	}
	form, err := data.CardForm(data.CardFormInput{Revision: q.draft.RevisionID, Photo: q.photo, Card: refs[0], Name: name, Basis: r.basis})
	if err != nil {
		return err
	}
	row, err := data.SubmitCardDraft(ctx, tx, data.CardDraftSubmit{Draft: q.draft, Change: r.revision(q.k, refs, operator), Form: form})
	if err != nil {
		return err
	}
	// 新代待核按回避规则下发候选来源。
	if err = data.IssueCardPool(ctx, tx, row, r.sources(ctx, tx, row, operator)); err != nil {
		return err
	}
	return r.finishCardReply(row)
}

// submitLegacyCard 兼容入职上传原件，重新建立换卡原单与修订。
func (r *cardProduction) submitLegacyCard(ctx context.Context, tx *ent.Tx, k CardBasis, in CardChange) error {
	operator := r.session.Operator()
	// 卡号与原因先密封，再建立只引用摘要的修订。
	refs, err := r.seal(ctx, tx, in, k.Scope.Subject)
	if err != nil {
		return err
	}
	row, err := data.CreateCardRevision(ctx, tx, r.revision(k, refs, operator))
	if err != nil {
		return err
	}
	// 原单、参与人和待核行同事务建立。
	if err = data.IssueCardPool(ctx, tx, row, r.sources(ctx, tx, row, operator)); err != nil {
		return err
	}
	return r.finishCardReply(row)
}

// finishCardReply 保存待核回执和命令结果。
func (r *cardProduction) finishCardReply(row *ent.HcmPerReview) error {
	r.reply = &api.CardSubmitReply{State: "PENDING", ReviewId: fmt.Sprint(row.ID), Generation: row.Generation}
	return r.session.FinishCommand(r.command, r.reply)
}

// sealDraft 换卡草稿的整卡、原因与卡面姓名对照值同单密封。
func (r *cardProduction) sealDraft(ctx context.Context, tx *ent.Tx, q cardSealInput) ([2]data.SecretRef, data.SecretRef, error) {
	var refs [2]data.SecretRef
	body, err := json.Marshal(map[string]string{"name": q.in.Bank, "number": q.in.Number})
	if err != nil {
		return refs, data.SecretRef{}, roles.ErrConflict
	}
	defer clear(body)
	store, base := r.draftSealStore(q.draft)
	// 卡号与原因、姓名各自使用独立密文用途。
	if refs[0], err = store.Write(ctx, tx, data.SecretWrite{Use: withScope(base, "card/change"), Item: "CARD", Plain: body}); err != nil {
		return refs, data.SecretRef{}, err
	}
	if refs[1], err = store.Write(ctx, tx, data.SecretWrite{Use: withScope(base, "card/change/reason"), Item: "REASON", Plain: []byte(q.in.Reason)}); err != nil {
		return refs, data.SecretRef{}, err
	}
	name, err := store.Write(ctx, tx, data.SecretWrite{Use: withScope(base, "card/change/name"), Item: "NAME", Plain: []byte(q.name)})
	return refs, name, err
}

// draftSealStore 构造换卡草稿密文用途，归属本人原单和主公司。
func (r *cardProduction) draftSealStore(draft data.MaterialDraft) (data.SecretRepo, data.SecretUse) {
	store := r.storeRepo
	store.Session = r.session.Operator().Actor
	// 正文用途绑定当前提交命令和来源原单。
	return store, data.SecretUse{Tenant: r.tenant, Book: r.session.Operator().Actor.BookID, Command: r.command.ID, Case: draft.CaseID,
		Person: r.target.Person, Company: r.company, Subject: draft.Docket.SubjectKey}
}

// withScope 复制用途并替换独立范围，避免互相覆盖。
func withScope(base data.SecretUse, scope string) data.SecretUse {
	base.Scope = scope
	return base
}

// revision 提交时冻结范围摘要、工作集、姓名和提交人授权。
func (r *cardProduction) revision(k CardBasis, refs [2]data.SecretRef, operator data.EntryOperator) data.CardRevision {
	return data.CardRevision{Tenant: k.Scope.Tenant, Book: k.Scope.Book, Command: r.command.ID, Person: r.target.Person,
		Subject: k.Scope.Subject, Employment: r.employment, Company: r.company, Org: r.org, Member: operator.Actor.MembershipID,
		Binding: operator.Binding, ActorKey: operator.Person, Card: refs[0], Reason: refs[1], Basis: r.basis,
		ScopeBasis: k.Scope.Basis, Profile: k.Scope.Profile, Works: k.Scope.Works, Name: k.Name, Submitter: k.Scope.Submitter,
		Photo: k.Photo, Edition: k.Edition, At: r.session.Now()}
}

// seal 整卡和原因分别密封，正文写后立即清除。
func (r *cardProduction) seal(ctx context.Context, tx *ent.Tx, in CardChange, subject string) ([2]data.SecretRef, error) {
	var refs [2]data.SecretRef
	body, err := json.Marshal(map[string]string{"name": in.Bank, "number": in.Number})
	if err != nil {
		return refs, roles.ErrConflict
	}
	defer clear(body)
	// 正文只在锁内落库，方法返回前清零。
	store := r.storeRepo
	store.Session = r.session.Operator().Actor
	base := data.SecretUse{Tenant: r.tenant, Book: r.session.Operator().Actor.BookID, Command: r.command.ID,
		// 兼容原照在换卡建单前密封，以本人的实际工作核验使用期限。
		Person: r.target.Person, Company: r.company, Subject: subject, Employment: r.employment}
	base.Scope = "card/change"
	if refs[0], err = store.Write(ctx, tx, data.SecretWrite{Use: base, Item: "CARD", Plain: body}); err != nil {
		return refs, err
	}
	// 原因单独密封，读取走另一条受控用途。
	base.Scope = "card/change/reason"
	refs[1], err = store.Write(ctx, tx, data.SecretWrite{Use: base, Item: "REASON", Plain: []byte(in.Reason)})
	return refs, err
}

// sources 与入池命令相同的一套回避规则，空来源由入池命令拒绝。
func (r *cardProduction) sources(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, o data.EntryOperator) []data.CardSource {
	parties, err := directory.LockedCardParties(ctx, tx, o, row)
	if err != nil {
		return nil
	}
	return r.cardSources(row, parties)
}

// cardSources 初次下发和重新派发共用回避条件与来源摘要。
func (r *cardProduction) cardSources(row *ent.HcmPerReview, parties directory.CardParties) []data.CardSource {
	out := make([]data.CardSource, 0, len(r.checkers))
	for _, g := range r.checkers {
		if !parties.Eligible(g, r.workIDs) {
			continue
		}
		basis := profileDigest(row.ID, row.Generation, r.workIDs, g.Authority)
		out = append(out, data.CardSource{Member: g.Member, Binding: g.Binding, Actor: g.Actor, Source: g.Authority, Basis: basis, Principal: g.Principal})
	}
	return out
}

// cardPhoto 只接受本企业、本人仍在用的整卡原件和实际版本。
func cardPhoto(ctx context.Context, tx *ent.Tx, person *ent.HcmPerPerson, id int64) (int64, error) {
	row, err := tx.HcmPerAsset.Query().Where(a.ID(id), a.TenantID(person.TenantID), a.Category("BANK_CARD"), a.SupersededAtIsNil()).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return 0, err
	}
	if err != nil || row.Edition <= 0 {
		return 0, roles.ErrNotFound
	}
	// 密文已清除时原件失效，查询故障不能视为已清除。
	secret, err := tx.HcmPerSecret.Query().Where(s.ID(row.SecretID), s.TenantID(person.TenantID), s.Item("ASSET"),
		s.CipherNotNil(), s.PurgedAtIsNil(), s.EraseState("OPEN")).Only(ctx)
	if ent.IsNotFound(err) {
		return 0, roles.ErrForbidden
	}
	if err != nil {
		return 0, err
	}
	if err = cardPhotoOwner(ctx, tx, person, secret); err != nil {
		return 0, err
	}
	return row.Edition, nil
}

// cardPhotoOwner 入职原件按真实主体用途核对，查询故障交给上层回滚。
func cardPhotoOwner(ctx context.Context, tx *ent.Tx, person *ent.HcmPerPerson, secret *ent.HcmPerSecret) error {
	if secret.PersonID != nil && *secret.PersonID == person.ID {
		return nil
	}
	ok, err := tx.HcmPerRetention.Query().Where(u.SecretID(secret.ID), u.TenantID(person.TenantID),
		u.SubjectKey(person.PersonKey), u.State("OPEN"), u.ClosedAtIsNil()).Exist(ctx)
	if err == nil && !ok {
		return roles.ErrForbidden
	}
	return err
}

// cardPending 同一人员的整卡申请只能有一笔待核。
func cardPending(ctx context.Context, tx *ent.Tx, person int64) (bool, error) {
	rows, err := tx.HcmPerDocket.Query().Where(d.PersonID(person), d.Kind("CARD")).All(ctx)
	if err != nil {
		return false, err
	}
	// 换卡原单只引用本人员修订，零引用不参与待核判断。
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.RevisionID > 0 {
			ids = append(ids, row.RevisionID)
		}
	}
	if len(ids) == 0 {
		return false, nil
	}
	return tx.HcmPerReview.Query().Where(rv.Kind("CARD"), rv.StateIn("PENDING", "BLOCKED"), rv.RevisionIDIn(ids...)).Exist(ctx)
}
