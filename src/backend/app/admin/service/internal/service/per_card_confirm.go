// 核对确认只在另一位 HR 看过本版原照且原申请未变化时采用一次新卡。
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	prof "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// cardConfirm 一次核对确认所需的平台、身份、请求和锁内对象。
type cardConfirm struct {
	platform *Platform                 // 当前服务
	access   directory.SelfAccess      // 登录身份
	session  *directory.ProfileSession // 资料事务
	in       *api.CardConfirmRequest   // 请求
	person   int64                     // 永久档案
	review   int64                     // 待核行
	row      *ent.HcmPerReview         // 当前申请
	pool     *ent.HcmPerTaskPool       // 当前来源
	checks   *cardChecks               // 核对结论与证据
	tx       *ent.Tx                   // 当前事务
	out      *api.CardConfirmReply     // 成功回执
	stop     error                     // 已提交重核后的对外冲突
}

// cardReassessReply 重核回收命令只留结果状态，不保存当前时间或机构。
type cardReassessReply struct {
	State string `json:"state"` // 失效或换代
}

// ConfirmCard 另一位 HR 看过原照后才能确认，版本或授权变化先重核回收。
func (s *Platform) ConfirmCard(ctx context.Context, in *api.CardConfirmRequest) (*api.CardConfirmReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.CardConfirmReply, error) {
		person, review, err := cardConfirmTarget(in, s.Materials != nil)
		if err != nil {
			return nil, err
		}
		// 确认与重核回收共用一次锁内会话，提交后由外层判断是否改回冲突。
		run := &cardConfirm{platform: s, access: access, in: in, person: person, review: review}
		err = access.Profile(ctx, directory.ProfileTarget{Person: person}, true, func(session *directory.ProfileSession) error {
			run.session, run.tx = session, session.Tx()
			return run.apply()
		})
		if err != nil {
			return nil, err
		}
		if run.stop != nil {
			return nil, run.stop
		}
		return run.out, nil
	})
}

// cardConfirmTarget 确认入口只接受人员、待核、依据与幂等请求号。
func cardConfirmTarget(in *api.CardConfirmRequest, ready bool) (int64, int64, error) {
	person, err := cardTarget(in.GetPersonId())
	review, rerr := per.RecordID(in.GetReviewId())
	if err != nil || rerr != nil || in.GetRequestId() == "" || in.GetGeneration() <= 0 || in.GetBasis() == "" || !ready {
		return 0, 0, roles.ErrInvalid
	}
	return person, review, nil
}

// apply 先判断是否需要重核回收，再在满足条件时创建确认命令。
func (c *cardConfirm) apply() error {
	// 同键重放只回读原回执，不能因待核已经完成而误报冲突。
	done, err := c.replay()
	if err != nil || done {
		return err
	}
	// 所有仓读取和写入都必须使用本次锁内会话上下文。
	ctx := c.session.Context()
	if err = c.load(ctx); err != nil {
		return err
	}
	c.checks = c.newChecks()
	decision, err := c.decisionApplication().Decision(ctx, c.tx)
	if err != nil {
		return err
	}
	if decision == "INVALID" || decision == "REASSIGN" {
		return c.reassess(ctx, decision)
	}
	// 只有全部条件满足才允许生成核看证据并采用新卡。
	if decision != "APPLY" {
		return roles.ErrConflict
	}
	return c.confirm(ctx)
}

// replay 读取同键已完成的确认回执。
func (c *cardConfirm) replay() (bool, error) {
	req := cardRequestIn{session: c.session, body: c.in, person: c.person}.of(c.in.GetRequestId(), "PER_CARD_CONFIRM")
	saved, err := c.session.Prior(req)
	if err != nil || saved == nil {
		return false, err
	}
	return true, cardReplay(saved, &c.out, nil)
}

// load 锁定当前人员待核行与本代来源，依据号必须匹配冻结摘要。
func (c *cardConfirm) load(ctx context.Context) error {
	o := c.session.Operator()
	// 待核行必须属于本人当前企业和账套，并精确到本次代次。
	row, err := c.tx.HcmPerReview.Query().Where(rv.ID(c.review), rv.Kind("CARD"), rv.State("PENDING"),
		rv.Generation(int32(c.in.GetGeneration())), rv.ObjectKey(fmt.Sprintf("card:%d", c.person))).Only(ctx)
	if err != nil {
		return roles.ErrConflict
	}
	if row.TenantID != int64(o.Actor.TenantID) || row.BookID != o.Actor.BookID {
		return roles.ErrForbidden
	}
	// 来源行必须仍属于当前登录人的同一代次。
	source, err := c.confirmSource(ctx, row, o)
	if err != nil {
		return roles.ErrForbidden
	}
	// 页面依据与冻结摘要不一致时只能重新预览。
	if c.in.GetBasis() != row.BasisDigest {
		return roles.ErrConflict
	}
	c.row, c.pool = row, source
	return nil
}

// newChecks 人工结论取请求，授权和已看结论由服务端重算。
func (c *cardConfirm) newChecks() *cardChecks {
	return &cardChecks{session: c.session, target: directory.ProfileTarget{Person: c.person}, store: c.store(),
		verdict: cardVerdict{recognition: c.in.GetRecognition(), explanation: strings.TrimSpace(c.in.GetExplanation()),
			otherOwner: c.in.GetOtherOwner(), ownerConfirmed: c.in.GetOwnerConfirmed()}}
}

// store 当前企业的受控资料仓储，未配置密钥时由上游拒绝。
func (c *cardConfirm) store() data.SecretRepo {
	return c.platform.Materials(int64(c.access.User.TenantID))
}

// decisionApplication 未创建命令前只用于判断当前版本是否仍需确认。
func (c *cardConfirm) decisionApplication() CardApplication {
	adoption := data.ProfileAdoption{Tenant: c.row.TenantID, Person: c.person, Field: "CARD",
		Revision: &c.row.RevisionID, At: c.session.Now()}
	return c.application(adoption)
}

// application 装配当前来源和应用层结论，证明号由服务端写入。
func (c *cardConfirm) application(adoption data.ProfileAdoption) CardApplication {
	o := c.session.Operator()
	claim := data.ReviewClaim{ID: c.row.ID, Book: c.row.BookID, Expected: c.row.Version, Generation: c.row.Generation,
		Basis: c.row.BasisDigest, Member: int64(o.Actor.MembershipID), Binding: o.Binding, Actor: o.Person,
		Principal: cardPoolPrincipal(c.pool)}
	source := data.ReviewSource{Pool: c.pool.ID, Version: c.pool.Version, Key: c.pool.SourceKey, Basis: c.pool.BasisDigest}
	return CardApplication{Operator: o, Source: source, Checks: c.checks,
		Command: data.CardCommand{Adoption: adoption, Claim: claim}}
}

// reassess 版本或授权变化先在本事务回收旧代，提交后再向调用方返回冲突。
func (c *cardConfirm) reassess(ctx context.Context, decision string) error {
	// 回收命令与升代、关池和撤销核看同事务落库。
	cmd, err := c.session.Record(c.reassessRequest(), "PENDING", "ACCEPTED")
	if err != nil {
		return err
	}
	adoption, err := c.adoption(ctx, cmd.ID)
	if err != nil {
		return err
	}
	if err = c.application(adoption).Reassess(ctx, c.tx); err != nil {
		return err
	}
	if err = c.finishReassessment(cmd, decision); err != nil {
		return err
	}
	// 重核已提交，外层据此改为冲突响应而不回滚回收结果。
	c.stop = roles.ErrConflict
	return nil
}

// reassessRequest 同一待核只能保留一笔回收命令，重试沿用原请求依据。
func (c *cardConfirm) reassessRequest() flow.Request {
	key := fmt.Sprintf("reassess:%d:%d:%s", c.review, c.row.Generation, c.in.GetRequestId())
	body := fmt.Sprintf("reassess:%d:%d", c.review, c.row.Generation)
	return cardRequestIn{session: c.session, body: body, person: c.person}.of(key, "PER_CARD_REASSESS")
}

// cardRetiredState 失效与换代分别记录，均不写入现值。
func cardRetiredState(decision string) string {
	if decision == "REASSIGN" {
		return "REASSIGNED"
	}
	return "INVALID"
}

// confirm 同键只回读，首次确认由服务端生成核看证据后一次采用。
func (c *cardConfirm) confirm(ctx context.Context) error {
	req := cardRequestIn{session: c.session, body: c.in, person: c.person}.of(c.in.GetRequestId(), "PER_CARD_CONFIRM")
	cmd, err := c.session.Record(req, "PENDING", "ACCEPTED")
	if err != nil {
		return err
	}
	adoption, err := c.adoption(ctx, cmd.ID)
	if err != nil {
		return err
	}
	if err = c.adoptViewed(ctx, adoption); err != nil {
		return err
	}
	return c.finish(ctx, cmd)
}

// adoptViewed 先保存同次意见及凭据，再令共用资料生效。
func (c *cardConfirm) adoptViewed(ctx context.Context, adoption data.ProfileAdoption) error {
	q := c.application(adoption)
	// 核看证据由本轮实际展示记录生成，不接受客户端指定证明号。
	c.checks.command = adoption.Command
	if err := c.checks.sealOpinion(c.row, c.in.GetExplanation()); err != nil {
		return err
	}
	q.Command.Reason = c.checks.reason
	proof, err := c.checks.StampCard(ctx, c.tx, c.reviewKey())
	if err != nil {
		return err
	}
	q.Command.Claim.Proof = proof
	return q.Confirm(ctx, c.tx)
}

// finish 采用成功后回读新卡版本并保存可重放回执。
func (c *cardConfirm) finish(ctx context.Context, cmd *ent.HcmCommand) error {
	row, err := c.currentProfile(ctx)
	if err != nil {
		return err
	}
	c.out = &api.CardConfirmReply{State: "APPLIED", ProfileId: fmt.Sprint(row.ID), Edition: row.Edition}
	return c.session.FinishCommand(cmd, c.out)
}

// adoption 采用只指向本单已密封的新卡和全部在职工作用途。
func (c *cardConfirm) adoption(ctx context.Context, cmd int64) (data.ProfileAdoption, error) {
	uses, err := c.uses(ctx)
	if err != nil {
		return data.ProfileAdoption{}, err
	}
	previous, expected, err := c.profileVersion(ctx)
	if err != nil {
		return data.ProfileAdoption{}, err
	}
	secret, err := c.secret(ctx)
	if err != nil {
		return data.ProfileAdoption{}, err
	}
	// 新卡只切换全部在职工作用途，原卡版本由 Previous/Expected 命中。
	return data.ProfileAdoption{Keys: c.store().Keys, Tenant: c.row.TenantID, Person: c.person, Field: "CARD",
		Previous: previous, Expected: expected, Secret: secret, Revision: &c.row.RevisionID, Command: cmd,
		At: c.session.Now(), Uses: uses}, nil
}

// uses 将当前全部在职工作转为采用用途，不允许只切换其中一家。
func (c *cardConfirm) uses(ctx context.Context) ([]data.ProfileUse, error) {
	works, err := c.session.Works(c.person, c.session.Now())
	if err != nil {
		return nil, err
	}
	uses := make([]data.ProfileUse, 0, len(works))
	for _, work := range works {
		uses = append(uses, work.Use)
	}
	return uses, nil
}

// secret 解析本单提交时密封的新整卡密文引用。
func (c *cardConfirm) secret(ctx context.Context) (int64, error) {
	payload, err := c.checks.payload(ctx, c.tx, c.row.RevisionID)
	if err != nil {
		return 0, err
	}
	return c.checks.cardSecret(ctx, c.tx, c.row, payload)
}

// profileVersion 读取当前在用整卡，首卡按空值处理。
func (c *cardConfirm) profileVersion(ctx context.Context) (int64, int64, error) {
	row, err := c.tx.HcmPerProfile.Query().Where(prof.TenantID(c.row.TenantID), prof.PersonID(c.person),
		prof.FieldCode("CARD"), prof.ActiveUntilIsNil()).Only(ctx)
	if ent.IsNotFound(err) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	return row.ID, row.Version, nil
}

// currentProfile 采用后读取新的现行版本供回执返回。
func (c *cardConfirm) currentProfile(ctx context.Context) (*ent.HcmPerProfile, error) {
	row, err := c.tx.HcmPerProfile.Query().Where(prof.TenantID(c.row.TenantID), prof.PersonID(c.person),
		prof.FieldCode("CARD"), prof.ActiveUntilIsNil()).Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// reviewKey 证据和核看定位只取实际核对人和本次待核代次。
func (c *cardConfirm) reviewKey() CardReviewKey {
	o := c.session.Operator()
	return CardReviewKey{Tenant: c.row.TenantID, Book: c.row.BookID, Revision: c.row.RevisionID, Review: c.row.ID,
		Generation: c.row.Generation, Pool: c.pool.ID, Member: int64(o.Actor.MembershipID), Binding: o.Binding,
		Actor: o.Person, Principal: cardPoolPrincipal(c.pool)}
}

// cardPoolPrincipal 来源行上的委托人只用于代理回避，自办为空。
func cardPoolPrincipal(p *ent.HcmPerTaskPool) string {
	if p == nil || p.PrincipalKey == nil {
		return ""
	}
	return *p.PrincipalKey
}

// confirmSource 优先选择与原照回执一致的实时来源，全部失权时保留旧行仅供重评。
func (c *cardConfirm) confirmSource(ctx context.Context, row *ent.HcmPerReview, o data.EntryOperator) (*ent.HcmPerTaskPool, error) {
	source, err := c.session.CurrentCardSource(c.person, row)
	if !errors.Is(err, roles.ErrForbidden) {
		return source, err
	}
	// 失权后的原池行只能触发回收，实际采用仍由 CardChecks 再次验权。
	return c.tx.HcmPerTaskPool.Query().Where(pool.TenantID(row.TenantID), pool.BookID(row.BookID), pool.ReviewID(row.ID), pool.Generation(row.Generation),
		pool.MemberID(int64(o.Actor.MembershipID)), pool.BindingID(o.Binding), pool.ActorKey(o.Person), pool.ClosedAtIsNil()).Order(ent.Asc(pool.FieldID)).First(ctx)
}
