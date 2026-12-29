// 员工详情的共用资料正式入口，只接受人员、版本和业务字段，不接受身份覆盖。
package service

import (
	"context"
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReadProfileBasis 预取当前人员全部工作、现值和授权范围，供一次性变更使用。
func (s *Platform) ReadProfileBasis(ctx context.Context, in *api.ProfileBasisRequest) (*api.ProfileBasisReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.ProfileBasisReply, error) {
		person, field, err := profileTarget(in.GetPersonId(), in.GetField())
		if err != nil || s.Materials == nil {
			return nil, data.ErrPERDependency
		}
		out := &api.ProfileBasisReply{PersonId: in.GetPersonId(), Field: field}
		err = access.Profile(ctx, directory.ProfileTarget{Person: person}, false, func(session *directory.ProfileSession) error {
			repo := &profileProduction{session: session, target: directory.ProfileTarget{Person: person}, storeRepo: s.Materials(int64(access.User.TenantID))}
			_, err = repo.LockProfile(session.Context(), session.Tx(), Correction{Field: field})
			out.Basis = repo.basis
			if err != nil || field == "PHONE" || len(repo.works) == 0 {
				return err
			}
			// 只有本次有权更正的字段可取同用途证明。
			out.Materials, err = materialSlots(session, data.MaterialDraftQuery{Person: person, Purpose: field, Subject: repo.subject, Company: repo.works[0].Use.Company, Basis: repo.basis})
			return err
		})
		return out, err
	})
}

// ChangeProfilePhone 由获权 HR 写原因直改手机，采用与审计在同一事务完成。
func (s *Platform) ChangeProfilePhone(ctx context.Context, in *api.ProfilePhoneRequest) (*api.ProfilePhoneReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.ProfilePhoneReply, error) {
		person, err := phoneTarget(in)
		if err != nil || s.Materials == nil {
			return nil, roles.ErrInvalid
		}
		return s.applyPhone(ctx, access, in, person)
	})
}

// phoneTarget 仅接受十进制人员号、手机字段和必要的幂等与范围输入。
func phoneTarget(in *api.ProfilePhoneRequest) (int64, error) {
	if in.GetRequestId() == "" || in.GetBasis() == "" || in.GetPhone() == "" || in.GetReason() == "" {
		return 0, roles.ErrInvalid
	}
	person, _, err := profileTarget(in.GetPersonId(), "PHONE")
	if err != nil {
		return 0, roles.ErrInvalid
	}
	return person, nil
}

// phoneApply 保存一次手机号直改会话内的输入与回执。
type phoneApply struct {
	access directory.SelfAccess     // 当前登录与选账身份
	in     *api.ProfilePhoneRequest // 正式请求
	person int64                    // 已核人员根
	out    *api.ProfilePhoneReply   // 采用后的脱敏回执
}

// applyPhone 在资料事务内执行预取、幂等回查和直改。
func (s *Platform) applyPhone(ctx context.Context, access directory.SelfAccess, in *api.ProfilePhoneRequest, person int64) (*api.ProfilePhoneReply, error) {
	a := phoneApply{access: access, in: in, person: person}
	err := access.Profile(ctx, directory.ProfileTarget{Person: person}, true, func(session *directory.ProfileSession) error {
		return s.phoneSession(session, &a)
	})
	return a.out, err
}

// phoneSession 真实资料锁内完成受理与采用，不接受调用方身份或公司。
func (s *Platform) phoneSession(session *directory.ProfileSession, a *phoneApply) error {
	repo := &profileProduction{session: session, target: directory.ProfileTarget{Person: a.person}, write: true,
		expected: a.in.GetBasis(), storeRepo: s.Materials(int64(a.access.User.TenantID))}
	req := profileRequest(session, a.in)
	saved, err := session.Prior(req)
	if err != nil || saved != nil {
		return profileReplay(saved, &a.out, err)
	}
	repo.command, err = session.Record(req, "PENDING", "ACCEPTED")
	if err != nil {
		return err
	}
	// 直改规则与密封采用共用同一锁内范围。
	correction := Correction{Field: "PHONE", Value: a.in.GetPhone(), Region: a.in.GetRegion(), Reason: a.in.GetReason()}
	svc := ProfileService{Repo: repo, Rules: profileRules{}}
	if err = svc.Change(session.Context(), session.Tx(), correction); err != nil {
		return err
	}
	a.out = repo.reply
	return nil
}

// profileTarget 仅接受十进制人员号及已开放的字段，路径不能携带企业或操作者。
func profileTarget(raw, field string) (int64, string, error) {
	person, err := per.RecordID(raw)
	if err != nil || fmt.Sprint(person) != raw || field != "PHONE" && field != "NAME" && field != "ID" {
		return 0, "", roles.ErrInvalid
	}
	return person, field, nil
}

// profileRequest 同键摘要包含实际业务意图，操作者只取锁内真实身份。
func profileRequest(session *directory.ProfileSession, in *api.ProfilePhoneRequest) flow.Request {
	operator := session.Operator()
	return flow.Request{TenantID: operator.Actor.TenantID, BookID: operator.Actor.BookID,
		ActorKey:   fmt.Sprintf("u:%d:m:%d:b:%d", operator.Actor.UserID, operator.Actor.MembershipID, operator.Binding),
		ActionCode: "PER_PHONE_EDIT", ObjectKey: "profile:" + in.GetPersonId(), RequestKey: in.GetRequestId(), Digest: profileDigest(in)}
}

// profileReplay 同键同义只回读原结果，反序列化失败按冲突处理。
func profileReplay(saved *ent.HcmCommand, out **api.ProfilePhoneReply, err error) error {
	if err != nil {
		return err
	}
	if saved == nil {
		return roles.ErrConflict
	}
	var reply api.ProfilePhoneReply
	if err = json.Unmarshal([]byte(saved.ResultRef), &reply); err != nil {
		return roles.ErrConflict
	}
	*out = &reply
	return nil
}
