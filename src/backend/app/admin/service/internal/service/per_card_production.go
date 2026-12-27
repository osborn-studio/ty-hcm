// 换卡生产适配把锁内授权、整卡密封和待核下发接到既有规则服务。
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// cardProduction 只在当前事务保存非敏感状态，不跨请求复用。
type cardProduction struct {
	session   *directory.ProfileSession // 统一事务和授权适配
	target    directory.ProfileTarget   // 本次人员
	storeRepo data.SecretRepo           // 平台注入的资料仓储
	command   *ent.HcmCommand           // 本次受理命令
	workIDs   []int64                   // 锁内全部在职工作
	company   string                    // 主职公司
	org       int64                     // 主职门店号
	tenant    int64                     // 企业
	expected  string                    // 页面预取的依据版本
	checkers  []per.ProfileGrant        // 回避筛选待核来源
	basis     string                    // 本次范围版本
	reply     *api.CardSubmitReply      // 已脱敏回执
}

// LockCard 锁内重算整卡、本人、照片和待核状态，不从请求接受已核准结论。
func (r *cardProduction) LockCard(ctx context.Context, tx *ent.Tx, photo int64) (CardBasis, error) {
	if r.session == nil || r.target.Person <= 0 || photo < 0 {
		return CardBasis{}, roles.ErrInvalid
	}
	operator := r.session.Operator()
	if err := operator.Lock(ctx, tx, 0, []int64{r.target.Person}); err != nil {
		return CardBasis{}, err
	}
	works, err := r.session.Works(r.target.Person, r.session.Now())
	if err != nil {
		return CardBasis{}, err
	}
	person, err := r.session.Person(r.target.Person)
	if err != nil || person.TenantID != int64(operator.Actor.TenantID) {
		return CardBasis{}, roles.ErrNotFound
	}
	scope, err := r.cardScope(ctx, tx, person, works)
	if err != nil {
		return CardBasis{}, err
	}
	edition := int64(0)
	if photo > 0 {
		if edition, err = cardPhoto(ctx, tx, person.ID, photo); err != nil {
			return CardBasis{}, err
		}
	}
	pending, err := cardPending(ctx, tx, person.ID)
	if err != nil {
		return CardBasis{}, err
	}
	return CardBasis{Scope: scope, Name: person.DisplayName, Photo: photo, Edition: edition, Pending: pending}, nil
}

// cardScope 装配人员主体、完整授权、现值摘要和在办状态。
func (r *cardProduction) cardScope(ctx context.Context, tx *ent.Tx, person *ent.HcmPerPerson, works []directory.ProfileWork) (ProfileContext, error) {
	operator, now := r.session.Operator(), r.session.Now()
	grants, err := r.session.Grants("requestCard", person.PersonKey, works, profileFields("CARD"))
	if err != nil {
		return ProfileContext{}, err
	}
	ids := profileWorkIDs(works)
	submitter := firstProfileGrant(grants, "requestCard", ids)
	aliases, err := r.session.Aliases()
	if err != nil {
		return ProfileContext{}, err
	}
	sent, err := r.session.EntrySubmitted(person.ID, person.PersonKey)
	if err != nil {
		return ProfileContext{}, err
	}
	current, err := currentCardRef(ctx, tx, person, now)
	if err != nil {
		return ProfileContext{}, err
	}
	scope := ProfileContext{Tenant: person.TenantID, Book: operator.Actor.BookID, Subject: person.PersonKey, Works: ids,
		Submitter: submitter, Aliases: aliases, EntrySubmitted: sent, Basis: profileDigest(person.ID, works, grants),
		Profile: profileDigest(current.ProfileID, current.Edition, current.Secret)}
	if !scope.allows("requestCard") {
		return ProfileContext{}, roles.ErrForbidden
	}
	r.workIDs, r.basis, r.tenant = ids, profileDigest(scope.Basis, scope.Profile, submitter.Authority), scope.Tenant
	r.company, r.org = works[0].Use.Company, cardOrg(works[0].Store)
	if r.expected != "" && r.expected != r.basis {
		return ProfileContext{}, roles.ErrConflict
	}
	r.checkers = r.session.CardCheckers(person.PersonKey, works)
	return scope, nil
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

// SubmitCard 同一事务密封整卡与原因、建立待核修订并按回避下发候选。
func (r *cardProduction) SubmitCard(ctx context.Context, tx *ent.Tx, k CardBasis, in CardChange) error {
	if r.command == nil || len(r.workIDs) == 0 || len(r.checkers) == 0 {
		return roles.ErrConflict
	}
	refs, err := r.seal(ctx, tx, in)
	if err != nil {
		return err
	}
	operator := r.session.Operator()
	revision := data.CardRevision{Tenant: k.Scope.Tenant, Book: k.Scope.Book, Command: r.command.ID, Person: r.target.Person,
		Subject: k.Scope.Subject, Company: r.company, Org: r.org, Member: operator.Actor.MembershipID,
		Binding: operator.Binding, ActorKey: operator.Person, Card: refs[0], Reason: refs[1], Basis: r.basis, At: r.session.Now()}
	row, err := data.CreateCardRevision(ctx, tx, revision)
	if err != nil {
		return err
	}
	if err = data.IssueCardPool(ctx, tx, row, r.sources(ctx, tx, row, operator)); err != nil {
		return err
	}
	r.reply = &api.CardSubmitReply{State: "PENDING", ReviewId: fmt.Sprint(row.ID), Generation: row.Generation}
	return r.session.FinishCommand(r.command, r.reply)
}

// seal 整卡和原因分别密封，正文写后立即清除。
func (r *cardProduction) seal(ctx context.Context, tx *ent.Tx, in CardChange) ([2]data.SecretRef, error) {
	var refs [2]data.SecretRef
	body, err := json.Marshal(map[string]string{"name": in.Bank, "number": in.Number})
	if err != nil {
		return refs, roles.ErrConflict
	}
	defer clear(body)
	store := r.storeRepo
	store.Session = r.session.Operator().Actor
	base := data.SecretUse{Tenant: r.tenant, Book: r.session.Operator().Actor.BookID, Command: r.command.ID,
		Person: r.target.Person, Company: r.company, Subject: r.session.Operator().Person}
	base.Scope = "card/change"
	if refs[0], err = store.Write(ctx, tx, data.SecretWrite{Use: base, Item: "CARD", Plain: body}); err != nil {
		return refs, err
	}
	base.Scope = "card/change/reason"
	refs[1], err = store.Write(ctx, tx, data.SecretWrite{Use: base, Item: "REASON", Plain: []byte(in.Reason)})
	return refs, err
}

// sources 与入池命令相同的一套回避规则，缺候选时仍可登记受阻。
func (r *cardProduction) sources(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, o data.EntryOperator) []data.CardSource {
	parties, err := directory.LockedCardParties(ctx, tx, o, row)
	if err != nil {
		return nil
	}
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

// cardPhoto 只接受本企业、本人仍在用的原件和实际版本。
func cardPhoto(ctx context.Context, tx *ent.Tx, person, id int64) (int64, error) {
	row, err := tx.HcmPerAsset.Query().Where(a.ID(id), a.SupersededAtIsNil()).Only(ctx)
	if err != nil || row.Edition <= 0 {
		return 0, roles.ErrNotFound
	}
	ok, err := tx.HcmPerSecret.Query().Where(s.ID(row.SecretID), s.PersonID(person), s.CipherNotNil(), s.PurgedAtIsNil(), s.EraseState("OPEN")).Exist(ctx)
	if err != nil || !ok {
		return 0, roles.ErrForbidden
	}
	return row.Edition, nil
}

// cardPending 同一人员的整卡申请只能有一笔待核。
func cardPending(ctx context.Context, tx *ent.Tx, person int64) (bool, error) {
	ids, err := tx.HcmPerDocket.Query().Where(d.PersonID(person), d.Kind("CARD")).Select(d.FieldRevisionID).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return false, err
	}
	return tx.HcmPerReview.Query().Where(rv.Kind("CARD"), rv.State("PENDING"), rv.RevisionIDIn(ids...)).Exist(ctx)
}
