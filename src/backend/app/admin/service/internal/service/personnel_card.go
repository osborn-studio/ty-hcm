// 换工资卡的正式入口：另一名 HR 独立核对，不进入审批。
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"

	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReadCardBasis 预取当前整卡、全部工作和授权范围，供一次性换卡使用。
func (s *Platform) ReadCardBasis(ctx context.Context, in *api.CardBasisRequest) (*api.CardBasisReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.CardBasisReply, error) {
		person, err := cardTarget(in.GetPersonId())
		if err != nil || s.Materials == nil {
			return nil, roles.ErrInvalid
		}
		out := &api.CardBasisReply{PersonId: in.GetPersonId()}
		target := directory.ProfileTarget{Person: person}
		// 只读预取：锁内复算授权、整卡版本和在办状态。
		err = access.Profile(ctx, target, false, func(session *directory.ProfileSession) error {
			repo := &cardProduction{session: session, target: target, storeRepo: s.Materials(int64(access.User.TenantID))}
			return repo.readCardBasis(out)
		})
		return out, err
	})
}

// readCardBasis 在办时只返回状态，避免后一次换卡引用待核的材料。
func (repo *cardProduction) readCardBasis(out *api.CardBasisReply) error {
	session := repo.session
	k, err := repo.LockCard(session.Context(), session.Tx(), 0)
	out.Basis, out.Pending = repo.basis, k.Pending
	if err != nil || k.Pending {
		return err
	}
	out.Materials, err = materialSlots(session, data.MaterialDraftQuery{Person: repo.target.Person, Employment: repo.employment, Purpose: "CARD", Subject: k.Scope.Subject, Company: repo.company, Basis: repo.basis})
	if len(out.Materials) == 1 {
		out.PhotoId = out.Materials[0].AssetId
		out.PhotoEdition, _ = per.RecordID(out.Materials[0].Edition)
	}
	return err
}

// SubmitCard 由获权 HR 提交新卡，采用留到另一名 HR 核对之后。
func (s *Platform) SubmitCard(ctx context.Context, in *api.CardSubmitRequest) (*api.CardSubmitReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.CardSubmitReply, error) {
		person, err := cardTarget(in.GetPersonId())
		photo, perr := per.RecordID(in.GetPhotoId())
		if err != nil || perr != nil || in.GetRequestId() == "" || in.GetBasis() == "" || s.Materials == nil {
			return nil, roles.ErrInvalid
		}
		target, varOut := directory.ProfileTarget{Person: person}, (*api.CardSubmitReply)(nil)
		err = access.Profile(ctx, target, true, func(session *directory.ProfileSession) error {
			return applyCardSubmit(cardSubmit{platform: s, access: access, session: session, target: target,
				in: in, person: person, photo: photo, out: &varOut})
		})
		return varOut, err
	})
}

// cardRequestIn 一条换卡命令的受控请求，凭证只由登录身份和业务对象决定。
type cardRequestIn struct {
	session *directory.ProfileSession // 当前资料会话
	body    any                       // 去敏前的请求体
	person  int64                     // 永久档案
}

// applyCardSubmit 同键重放只回读，换键或有在办时拒绝，正文不落明文。
func applyCardSubmit(c cardSubmit) error {
	s, access, session, target, in, person, photo, out := c.platform, c.access, c.session, c.target, c.in, c.person, c.photo, c.out
	repo := &cardProduction{session: session, target: target, storeRepo: s.Materials(int64(access.User.TenantID)), expected: in.GetBasis()}
	req := cardRequestIn{session: session, body: in, person: person}.of(in.GetRequestId(), "PER_CARD_SUBMIT")
	saved, err := session.Prior(req)
	if err != nil || saved != nil {
		return cardReplay(saved, out, err)
	}
	// 命令先按待核登记，采用留到另一位 HR 实际核看原照之后。
	if repo.command, err = session.Record(req, "PENDING", "ACCEPTED"); err != nil {
		return err
	}
	change := CardChange{Bank: in.GetBank(), Number: in.GetNumber(), Holder: in.GetHolder(),
		Photo: photo, Edition: in.GetPhotoEdition(), Reason: in.GetReason()}
	if err = (CardService{Repo: repo}).Submit(session.Context(), session.Tx(), change); err != nil {
		return err
	}
	*out = repo.reply
	return nil
}

// cardSubmit 一次提交所需的平台、身份和请求，避免长参数列表。
type cardSubmit struct {
	platform *Platform                 // 当前服务
	access   directory.SelfAccess      // 登录身份
	session  *directory.ProfileSession // 资料会话
	target   directory.ProfileTarget   // 办理对象
	in       *api.CardSubmitRequest    // 请求
	person   int64                     // 永久档案
	photo    int64                     // 原件
	out      **api.CardSubmitReply     // 回执
}

// ListCardReviews 只列出本人仍有待核来源的换卡申请，不返回原文。
func (s *Platform) ListCardReviews(ctx context.Context, in *api.CardReviewQuery) (*api.CardReviewListReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.CardReviewListReply, error) {
		person, err := cardTarget(in.GetPersonId())
		if err != nil {
			return nil, roles.ErrInvalid
		}
		if in.GetReviewId() != "" || in.GetGeneration() != 0 {
			return s.cardDecision(ctx, access, in, person)
		}
		out := &api.CardReviewListReply{}
		target := directory.ProfileTarget{Person: person}
		// 待核列表只按当前登录人自己的开放来源过滤。
		err = access.Profile(ctx, target, true, func(session *directory.ProfileSession) error {
			rows, err := cardQueue(session, person)
			if err != nil {
				return err
			}
			out.Items = rows
			return nil
		})
		return out, err
	})
}

// cardQueue 人员换卡在办排他，复核真实来源后才返回唯一待核。
func cardQueue(session *directory.ProfileSession, person int64) ([]*api.CardReviewItem, error) {
	row, err := session.PendingCard(person)
	if err != nil || row == nil {
		return nil, err
	}
	row, err = reviewCardQueue(session, person, row)
	if err != nil || row == nil {
		return nil, err
	}
	item := cardItem(row, person)
	item.RecognitionHints, err = cardHints(session, row)
	return []*api.CardReviewItem{item}, err
}

// cardItem 待核行只给定位、代次、依据摘要和提交时刻。
func cardItem(row *ent.HcmPerReview, person int64) *api.CardReviewItem {
	return &api.CardReviewItem{ReviewId: fmt.Sprint(row.ID), Generation: row.Generation, PersonId: fmt.Sprint(person),
		State: row.State, Basis: row.BasisDigest, SubmittedAt: row.CreatedAt.UTC().Format(time.RFC3339)}
}

// ReturnCard 核对人退回只关闭本代来源，原卡与其他版本均不改动。
func (s *Platform) ReturnCard(ctx context.Context, in *api.CardReturnRequest) (*api.CardReturnReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.CardReturnReply, error) {
		person, err := cardTarget(in.GetPersonId())
		review, rerr := per.RecordID(in.GetReviewId())
		_, valid := per.ProfileText(strings.TrimSpace(in.GetReason()), 500)
		if err != nil || rerr != nil || in.GetRequestId() == "" || in.GetGeneration() <= 0 || !valid || s.Materials == nil {
			return nil, roles.ErrInvalid
		}
		target, varOut := directory.ProfileTarget{Person: person}, (*api.CardReturnReply)(nil)
		err = access.Profile(ctx, target, true, func(session *directory.ProfileSession) error {
			return applyCardReturn(session, cardReturn{store: s.Materials(int64(access.User.TenantID)), request: in, person: person, review: review, out: &varOut})
		})
		return varOut, err
	})
}

// cardReturn 一次退回所需的请求、对象和回执。
type cardReturn struct {
	store   data.SecretRepo        // 核对意见使用的企业资料库
	pool    *ent.HcmPerTaskPool    // 本次核对的实际授权来源
	request *api.CardReturnRequest // 请求
	person  int64                  // 永久档案
	review  int64                  // 待核行
	out     **api.CardReturnReply  // 回执
}

// applyCardReturn 同键重放只回读，退回只关本代来源。
func applyCardReturn(session *directory.ProfileSession, c cardReturn) error {
	req := cardRequestIn{session: session, body: c.request, person: c.person}.of(c.request.GetRequestId(), "PER_CARD_RETURN")
	saved, err := session.Prior(req)
	if err != nil {
		return err
	}
	// 幂等重试也必须重查原办理人此刻是否仍有核对权限。
	row, err := c.returnable(session, saved != nil)
	if err != nil {
		return err
	}
	if saved != nil {
		return cardReplay(saved, c.out, nil)
	}
	return c.close(session, row, req)
}

// close 登记退回、关池并记录同键回执。
func (c cardReturn) close(session *directory.ProfileSession, row *ent.HcmPerReview, req flow.Request) error {
	cmd, err := session.Record(req, "PENDING", "ACCEPTED")
	if err != nil {
		return err
	}

	// 关闭本代行、来源和排他，原卡与其他版本都不动。
	closeRow, err := c.returnProof(session, row, cmd.ID)
	if err != nil {
		return err
	}
	if err = closeCardReturn(session, row, closeRow); err != nil {
		return err
	}
	*c.out = &api.CardReturnReply{State: "RETURNED", ReviewId: fmt.Sprint(row.ID)}
	return session.FinishCommand(cmd, *c.out)
}

// closeCardReturn 关闭本代待核行与全部来源，并释放本人换卡排他。
func closeCardReturn(session *directory.ProfileSession, row *ent.HcmPerReview, closeRow data.CardClose) error {
	ctx, tx := session.Context(), session.Tx()
	if err := data.CloseCardReview(ctx, tx, closeRow); err != nil {
		return err
	}
	if err := data.CloseCardPool(ctx, tx, row, closeRow.At); err != nil {
		return err
	}
	return data.ReleaseCardDocket(ctx, tx, row, closeRow.At)
}

// returnable 先核实待核与人员的对应关系，再重算核对人资格，最后比对页面依据。
func (c *cardReturn) returnable(session *directory.ProfileSession, replay bool) (*ent.HcmPerReview, error) {
	o := session.Operator()
	state := "PENDING"
	if replay {
		state = "RETURNED"
	}
	row, err := session.Tx().HcmPerReview.Query().Where(rv.ID(c.review), rv.Kind("CARD"), rv.State(state),
		rv.Generation(c.request.GetGeneration()), rv.ObjectKey(fmt.Sprintf("card:%d", c.person)),
		rv.TenantID(int64(o.Actor.TenantID)), rv.BookID(o.Actor.BookID)).Only(session.Context())
	if err != nil {
		return nil, roles.ErrConflict
	}
	// 已关池仅允许同键回读，不能再次退回。
	if c.pool, err = session.CurrentCardSource(c.person, row); err != nil {
		return nil, err
	}
	if row.BasisDigest != c.request.GetBasis() {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// cardTarget 只接受十进制人员号，企业账套取当前会话。
func cardTarget(raw string) (int64, error) {
	person, err := per.RecordID(raw)
	if err != nil || fmt.Sprint(person) != raw {
		return 0, roles.ErrInvalid
	}
	return person, nil
}

// cardRequest 同键摘要包含实际业务意图，操作者只取锁内真实身份。
func (c cardRequestIn) of(key, action string) flow.Request {
	operator := c.session.Operator()
	return flow.Request{TenantID: operator.Actor.TenantID, BookID: operator.Actor.BookID,
		ActorKey:   fmt.Sprintf("u:%d:m:%d:b:%d", operator.Actor.UserID, operator.Actor.MembershipID, operator.Binding),
		ActionCode: action, ObjectKey: fmt.Sprintf("card:%d", c.person), RequestKey: key, Digest: profileDigest(c.body)}
}

// cardReplay 同键同义只回读原结果，反序列化失败按冲突处理。
func cardReplay[T any](saved *ent.HcmCommand, out *T, err error) error {
	if err != nil {
		return err
	}
	if saved == nil {
		return roles.ErrConflict
	}
	var reply T
	if err = json.Unmarshal([]byte(saved.ResultRef), &reply); err != nil {
		return roles.ErrConflict
	}
	*out = reply
	return nil
}
