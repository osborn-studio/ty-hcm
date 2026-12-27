// 换工资卡的正式入口：另一名 HR 独立核对，不进入审批。
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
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
		err = access.Profile(ctx, target, false, func(session *directory.ProfileSession) error {
			repo := &cardProduction{session: session, target: target, storeRepo: s.Materials(int64(access.User.TenantID))}
			k, err := repo.LockCard(session.Context(), session.Tx(), 0)
			out.Basis, out.Pending = repo.basis, k.Pending
			return err
		})
		return out, err
	})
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
			repo := &cardProduction{session: session, target: target, storeRepo: s.Materials(int64(access.User.TenantID)), expected: in.GetBasis()}
			req := cardRequest(session, in.GetRequestId(), "PER_CARD_SUBMIT", in, person)
			saved, err := session.Prior(req)
			if err != nil || saved != nil {
				return cardReplay(saved, &varOut, err)
			}
			repo.command, err = session.Record(req, "PENDING", "ACCEPTED")
			if err != nil {
				return err
			}
			change := CardChange{Bank: in.GetBank(), Number: in.GetNumber(), Holder: in.GetHolder(),
				Photo: photo, Edition: in.GetPhotoEdition(), Reason: in.GetReason()}
			if err = (CardService{Repo: repo}).Submit(session.Context(), session.Tx(), change); err != nil {
				return err
			}
			varOut = repo.reply
			return nil
		})
		return varOut, err
	})
}

// ListCardReviews 只列出本人仍有待核来源的换卡申请，不返回原文。
func (s *Platform) ListCardReviews(ctx context.Context, in *api.CardReviewQuery) (*api.CardReviewListReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.CardReviewListReply, error) {
		person, err := cardTarget(in.GetPersonId())
		if err != nil {
			return nil, roles.ErrInvalid
		}
		out := &api.CardReviewListReply{}
		target := directory.ProfileTarget{Person: person}
		err = access.Profile(ctx, target, false, func(session *directory.ProfileSession) error {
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

// cardQueue 逐条回读本代本人的有效来源，已关闭来源不再出现在待核。
func cardQueue(session *directory.ProfileSession, person int64) ([]*api.CardReviewItem, error) {
	o := session.Operator()
	ids, err := session.Tx().HcmPerDocket.Query().Where(d.PersonID(person), d.Kind("CARD")).Select(d.FieldRevisionID).IDs(session.Context())
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	rows, err := session.Tx().HcmPerReview.Query().Where(rv.Kind("CARD"), rv.State("PENDING"), rv.RevisionIDIn(ids...)).Order(ent.Asc(rv.FieldID)).All(session.Context())
	if err != nil {
		return nil, err
	}
	out := make([]*api.CardReviewItem, 0, len(rows))
	for _, row := range rows {
		ok, err := session.Tx().HcmPerTaskPool.Query().Where(p.ReviewID(row.ID), p.Generation(row.Generation), p.MemberID(int64(o.Actor.MembershipID)),
			p.BindingID(o.Binding), p.ActorKey(o.Person), p.ClosedAtIsNil()).Exist(session.Context())
		if err != nil || !ok {
			continue
		}
		out = append(out, cardItem(row, person))
	}
	return out, nil
}

// cardItem 待核行只给定位、代次和提交时刻。
func cardItem(row *ent.HcmPerReview, person int64) *api.CardReviewItem {
	return &api.CardReviewItem{ReviewId: fmt.Sprint(row.ID), Generation: row.Generation, PersonId: fmt.Sprint(person),
		State: row.State, SubmittedAt: row.CreatedAt.UTC().Format(time.RFC3339)}
}

// ReturnCard 核对人退回只关闭本代来源，原卡与其他版本均不改动。
func (s *Platform) ReturnCard(ctx context.Context, in *api.CardReturnRequest) (*api.CardReturnReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.CardReturnReply, error) {
		person, err := cardTarget(in.GetPersonId())
		review, rerr := per.RecordID(in.GetReviewId())
		if err != nil || rerr != nil || in.GetRequestId() == "" || in.GetGeneration() <= 0 {
			return nil, roles.ErrInvalid
		}
		target, varOut := directory.ProfileTarget{Person: person}, (*api.CardReturnReply)(nil)
		err = access.Profile(ctx, target, true, func(session *directory.ProfileSession) error {
			req := cardRequest(session, in.GetRequestId(), "PER_CARD_RETURN", in, person)
			saved, err := session.Prior(req)
			if err != nil || saved != nil {
				return cardReplay(saved, &varOut, err)
			}
			cmd, err := session.Record(req, "PENDING", "ACCEPTED")
			if err != nil {
				return err
			}
			row, err := cardReturnable(session, review, in.GetGeneration())
			if err != nil {
				return err
			}
			at := session.Now()
			if err = data.CloseCardReview(session.Context(), session.Tx(), row.ID, row.Version, row.Generation, at); err != nil {
				return err
			}
			if err = data.CloseCardPool(session.Context(), session.Tx(), row, at); err != nil {
				return err
			}
			varOut = &api.CardReturnReply{State: "RETURNED", ReviewId: fmt.Sprint(row.ID)}
			return session.FinishCommand(cmd, varOut)
		})
		return varOut, err
	})
}

// cardReturnable 退回人须有本代仍开放的来源，且核对行仍在同一修订待核。
func cardReturnable(session *directory.ProfileSession, review int64, generation int32) (*ent.HcmPerReview, error) {
	o := session.Operator()
	row, err := session.Tx().HcmPerReview.Query().Where(rv.ID(review), rv.Kind("CARD"), rv.State("PENDING"), rv.Generation(generation),
		rv.TenantID(int64(o.Actor.TenantID)), rv.BookID(o.Actor.BookID)).Only(session.Context())
	if err != nil {
		return nil, roles.ErrConflict
	}
	ok, err := session.Tx().HcmPerTaskPool.Query().Where(p.ReviewID(row.ID), p.Generation(row.Generation), p.MemberID(int64(o.Actor.MembershipID)),
		p.BindingID(o.Binding), p.ActorKey(o.Person), p.ClosedAtIsNil()).Exist(session.Context())
	if err != nil || !ok {
		return nil, roles.ErrForbidden
	}
	return row, nil
}

// ConfirmCard 核对确认在核看证据接入前一律拒绝，绝不凭页面字段采用。
func (s *Platform) ConfirmCard(ctx context.Context, in *api.CardConfirmRequest) (*api.CardConfirmReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.CardConfirmReply, error) {
		if _, err := cardTarget(in.GetPersonId()); err != nil {
			return nil, roles.ErrInvalid
		}
		return nil, data.ErrPERDependency
	})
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
func cardRequest(session *directory.ProfileSession, key, action string, in any, person int64) flow.Request {
	operator := session.Operator()
	return flow.Request{TenantID: operator.Actor.TenantID, BookID: operator.Actor.BookID,
		ActorKey:   fmt.Sprintf("u:%d:m:%d:b:%d", operator.Actor.UserID, operator.Actor.MembershipID, operator.Binding),
		ActionCode: action, ObjectKey: fmt.Sprintf("card:%d", person), RequestKey: key, Digest: profileDigest(in)}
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
