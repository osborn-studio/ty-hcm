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
			return err
		})
		return out, err
	})
}

// ChangeProfilePhone 由获权 HR 写原因直改手机，采用与审计在同一事务完成。
func (s *Platform) ChangeProfilePhone(ctx context.Context, in *api.ProfilePhoneRequest) (*api.ProfilePhoneReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.ProfilePhoneReply, error) {
		person, _, err := profileTarget(in.GetPersonId(), "PHONE")
		if err != nil || in.GetRequestId() == "" || in.GetBasis() == "" || s.Materials == nil {
			return nil, roles.ErrInvalid
		}
		var out *api.ProfilePhoneReply
		err = access.Profile(ctx, directory.ProfileTarget{Person: person}, true, func(session *directory.ProfileSession) error {
			repo := &profileProduction{session: session, target: directory.ProfileTarget{Person: person}, write: true, expected: in.GetBasis(), storeRepo: s.Materials(int64(access.User.TenantID))}
			req := profileRequest(session, in)
			saved, err := session.Prior(req)
			if err != nil || saved != nil {
				return profileReplay(saved, &out, err)
			}
			repo.command, err = session.Record(req, "PENDING", "ACCEPTED")
			if err != nil {
				return err
			}
			correction := Correction{Field: "PHONE", Value: in.GetPhone(), Region: in.GetRegion(), Reason: in.GetReason()}
			svc := ProfileService{Repo: repo, Rules: profileRules{}}
			if err = svc.Change(session.Context(), session.Tx(), correction); err != nil {
				return err
			}
			out = repo.reply
			return nil
		})
		return out, err
	})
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
