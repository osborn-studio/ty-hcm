// 核对人原照传输与展示回执沿用 0019/0021 的逐块复权和逐件留痕。
package service

import (
	"bytes"
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardDisplay 当前核对人的原照定位与展示回执能力。
type CardDisplay struct {
	Access directory.CardView // 本代核看定位
	ctx    context.Context    // 锁内已核会话上下文
}

// cardDisplay 只按当前登录人和待核定位构造核看能力，不接受任意原件编号。
func (s *Platform) cardDisplay(ctx context.Context, access directory.SelfAccess, person, review int64) (CardDisplay, error) {
	var view directory.CardView
	var viewCtx context.Context
	target := directory.ProfileTarget{Person: person}
	err := access.Profile(ctx, target, false, func(session *directory.ProfileSession) error {
		var err error
		// 只携带核对账号和原照定位，后续传输重查整份授权。
		store := s.Materials(int64(access.User.TenantID))
		store.Session = session.Operator().Actor
		view, err = session.LoadCardView(store, person, review, requireCardSubmission)
		viewCtx = session.Context()
		return err
	})
	if err != nil {
		return CardDisplay{}, roles.ErrForbidden
	}
	return CardDisplay{Access: view, ctx: viewCtx}, nil
}

// Download 复用 0021 的逐块复权、截止和传输失败留痕。
func (d CardDisplay) Download(ctx context.Context, q per.ViewRequest, send ViewWriter, out *api.CardPhotoReply) (string, error) {
	transfer := &data.CardTransfer{ViewRepo: d.Access.Repo(), Entry: d.Access.Entry, Person: d.Access.Person}
	v := ViewService{Store: transfer}
	if d.ctx != nil {
		ctx = d.ctx
	}
	key, err := v.Download(ctx, q, send)
	if err == nil {
		out.Bank, out.Number = transfer.Bank, transfer.Number
		out.OldBank, out.OldNumber = transfer.OldBank, transfer.OldNumber
	}
	return key, err
}

// Displayed 只在本人核对用途闭合展示，普通查阅或审批回执不可替代。
func (d CardDisplay) Displayed(ctx context.Context, t per.ViewTicket) error {
	if t.ReadKey == "" || !t.Request.Valid() || t.Request.Route != d.Access.Route() || t.Request.Route.Purpose != "CARD" {
		return roles.ErrForbidden
	}
	if d.ctx != nil {
		ctx = d.ctx
	}
	if err := d.Access.Repo().CardShown(ctx, t); err != nil {
		return errView
	}
	return nil
}

// ReadCardPhoto 核对人按本代待核取原照，传输完成不等于已经展示。
func (s *Platform) ReadCardPhoto(ctx context.Context, in *api.CardPhotoRequest) (*api.CardPhotoReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.CardPhotoReply, error) {
		person, review, err := cardPhotoTarget(in.GetPersonId(), in.GetReviewId(), in.GetGeneration(), s.Materials != nil)
		if err != nil {
			return nil, err
		}
		display, err := s.cardDisplay(ctx, access, person, review)
		if err != nil {
			return nil, err
		}
		if display.Access.Person != person || int32(in.GetGeneration()) != display.Access.Generation {
			return nil, roles.ErrConflict
		}
		return cardPhotoBody(ctx, display, in)
	})
}

// DisplayCardPhoto 登记本人确认已完整展示原照，必须使用同次传输键。
func (s *Platform) DisplayCardPhoto(ctx context.Context, in *api.CardDisplayRequest) (*api.CardDisplayReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.CardDisplayReply, error) {
		person, review, err := cardPhotoTarget(in.GetPersonId(), in.GetReviewId(), in.GetGeneration(), s.Materials != nil)
		if err != nil || in.GetViewKey() == "" {
			return nil, roles.ErrInvalid
		}
		display, err := s.cardDisplay(ctx, access, person, review)
		if err != nil {
			return nil, err
		}
		if display.Access.Person != person || int32(in.GetGeneration()) != display.Access.Generation {
			return nil, roles.ErrConflict
		}
		// 展示回执必须精确到同一次传输和原照版本。
		req := per.ViewRequest{Route: display.Access.Route(), Asset: display.Access.Photo, Edition: display.Access.Edition}
		ticket := per.ViewTicket{Request: req, ReadKey: in.GetViewKey()}
		if err = display.Displayed(ctx, ticket); err != nil {
			return nil, roles.ErrForbidden
		}
		return &api.CardDisplayReply{State: "VIEWED"}, nil
	})
}

// cardPhotoTarget 原照入口只接受十进制人员、待核行和正值代次。
func cardPhotoTarget(rawPerson, rawReview string, generation int32, ready bool) (int64, int64, error) {
	person, err := cardTarget(rawPerson)
	review, rerr := per.RecordID(rawReview)
	if err != nil || rerr != nil || generation <= 0 || !ready {
		return 0, 0, roles.ErrInvalid
	}
	return person, review, nil
}

// cardPhotoBody 同步收齐受控交付的字节后返回一次性查看键。
func cardPhotoBody(ctx context.Context, display CardDisplay, in *api.CardPhotoRequest) (*api.CardPhotoReply, error) {
	req := per.ViewRequest{Route: display.Access.Route(), Asset: display.Access.Photo, Edition: display.Access.Edition}
	reply := &api.CardPhotoReply{PhotoId: fmt.Sprint(display.Access.Photo), PhotoEdition: display.Access.Edition}
	var out bytes.Buffer
	key, err := display.Download(ctx, req, func(_ context.Context, body []byte) (int, error) {
		return out.Write(body)
	}, reply)
	if err != nil {
		return nil, errView
	}
	reply.Content, reply.ViewKey = out.Bytes(), key
	return reply, nil
}
