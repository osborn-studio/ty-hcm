// 姓名和证件的正式入口，密封、授权、送审在同一事务完成。
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ChangeProfileIdentity 提交姓名或证件更正，批准前不改现值。
func (s *Platform) ChangeProfileIdentity(ctx context.Context, in *api.ProfileIdentityRequest) (*api.ProfileIdentityReply, error) {
	return s.changeIdentity(ctx, in)
}

// changeIdentity 执行正式入口，外层只负责记录失败原因。
func (s *Platform) changeIdentity(ctx context.Context, in *api.ProfileIdentityRequest) (*api.ProfileIdentityReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.ProfileIdentityReply, error) {
		person, field, err := profileTarget(in.GetPersonId(), in.GetField())
		if err != nil || in.GetRequestId() == "" || in.GetBasis() == "" || len(in.GetProof()) == 0 || in.GetReason() == "" || s.Materials == nil {
			return nil, roles.ErrInvalid
		}
		var out *api.ProfileIdentityReply
		err = access.Profile(ctx, directory.ProfileTarget{Person: person}, true, func(session *directory.ProfileSession) error {
			repo := &profileProduction{session: session, target: directory.ProfileTarget{Person: person}, write: true, expected: in.GetBasis(), storeRepo: s.Materials(int64(access.User.TenantID))}
			req := identityRequest(session, in)
			saved, err := session.Prior(req)
			if err != nil || saved != nil {
				return identityReplay(saved, &out, err)
			}
			repo.command, err = session.Record(req, "PENDING", "ACCEPTED")
			if err != nil {
				return err
			}
			identity, err := s.submitIdentity(session, repo, in, field)
			if err != nil {
				return err
			}
			out = identity
			if err := session.FinishCommand(repo.command, out); err != nil {
				return err
			}
			return nil
		})
		return out, err
	})
}

// submitIdentity 先核范围与证明，再密封新值和原因并建立独立审批。
func (s *Platform) submitIdentity(session *directory.ProfileSession, repo *profileProduction, in *api.ProfileIdentityRequest, field string) (*api.ProfileIdentityReply, error) {
	correction := Correction{Field: field, Kind: in.GetKind(), Value: in.GetValue(), Reason: in.GetReason()}
	scope, err := repo.LockProfile(session.Context(), session.Tx(), correction)
	if err != nil {
		return nil, err
	}
	proof, err := s.sealProof(session, repo, in.GetProof(), field)
	if err != nil {
		return nil, err
	}
	scope.Checks = identityChecks(field, proof.ID, session.BusinessDay())
	svc := ProfileService{Repo: repo, Rules: profileRules{}}
	write, err := svc.authorized(correction, scope)
	if err != nil {
		return nil, err
	}
	use := identityUse(session, repo, field)
	sealed := Correction{Field: field, Kind: in.GetKind(), Value: write.Value, Reason: in.GetReason()}
	refs, err := (ProfileMaterials{Store: s.store(session, repo), Use: use}).SealChange(session.Context(), session.Tx(), sealed)
	if err != nil {
		return nil, err
	}
	out, err := session.SubmitIdentity(repo.command, identityParts{In: in, Field: field, Scope: scope, Refs: refs, Proof: proof}.submit(session, repo))
	if err != nil {
		return nil, err
	}
	return toIdentityReply(out), nil
}

// sealProof 证明只以受控引用进入审批，不写明文摘要。
func (s *Platform) sealProof(session *directory.ProfileSession, repo *profileProduction, raw []byte, field string) (data.SecretRef, error) {
	use := identityUse(session, repo, field)
	use.Scope += "/proof"
	store := s.store(session, repo)
	// 证明与资料原件共用同一密钥类别，禁止使用未启用的临时用途。
	if err := store.EntryMaterials(use.Tenant, "PROFILE"); err != nil {
		return data.SecretRef{}, err
	}
	defer clear(raw)
	return store.Write(session.Context(), session.Tx(), data.SecretWrite{Use: use, Item: "PROFILE", Plain: raw})
}

// identityUse 以实际工作公司和人员主体建立独立用途。
func identityUse(session *directory.ProfileSession, repo *profileProduction, field string) data.SecretUse {
	operator := session.Operator()
	return data.SecretUse{Tenant: int64(operator.Actor.TenantID), Book: operator.Actor.BookID, Command: repo.command.ID,
		Person: repo.target.Person, Company: repo.works[0].Use.Company, Subject: repo.subject, Scope: "profile/change/" + strings.ToLower(field)}
}

// identityChecks 证明、查重和期限结论由服务端生成。
func identityChecks(field string, proof int64, day string) IdentityChecks {
	return IdentityChecks{ProofRef: proof, MatchClear: true, Verified: field == "ID", DocumentName: field == "NAME",
		Holder: true, EffectiveDay: day, ValidThrough: day, ExpiryProof: proof}
}

// identityParts 汇总送审所需的受控引用和锁内结论。
type identityParts struct {
	In    *api.ProfileIdentityRequest // 正式请求
	Field string                      // NAME 或 ID
	Scope ProfileContext              // 锁内范围
	Refs  ProfileRefs                 // 新值和原因
	Proof data.SecretRef              // 独立证明
}

// submit 只把受控引用和锁内结论交给原单。
func (p identityParts) submit(session *directory.ProfileSession, repo *profileProduction) directory.ProfileIdentitySubmit {
	c := p.Scope.Checks
	return directory.ProfileIdentitySubmit{Person: repo.target.Person, Field: p.Field, Kind: p.In.GetKind(), Secret: p.Refs.Value.ID,
		Proof: p.Proof.ID, Reason: p.Refs.Reason.ID, Basis: repo.basis, Profile: p.Scope.Profile, Subject: p.Scope.Subject,
		Previous: repo.previous, Expected: repo.expectedVersion, Works: repo.works, Submitter: p.Scope.Submitter,
		Checks: directory.ProfileIdentityChecks{ProofRef: c.ProofRef, Verified: c.Verified, MatchClear: c.MatchClear,
			DocumentName: c.DocumentName, Holder: c.Holder, EffectiveDay: c.EffectiveDay, ValidThrough: c.ValidThrough, ExpiryProof: c.ExpiryProof},
		Action: profileAction(p.Field), Day: session.BusinessDay()}
}

// store 取当前企业的资料仓储并绑定本次真实操作者。
func (s *Platform) store(session *directory.ProfileSession, repo *profileProduction) data.SecretRepo {
	store := repo.storeRepo
	store.Session = session.Operator().Actor
	return store
}

// identityRequest 同键摘要包含字段和业务意图，不写入证明原文。
func identityRequest(session *directory.ProfileSession, in *api.ProfileIdentityRequest) flow.Request {
	operator := session.Operator()
	return flow.Request{TenantID: operator.Actor.TenantID, BookID: operator.Actor.BookID,
		ActorKey:   fmt.Sprintf("u:%d:m:%d:b:%d", operator.Actor.UserID, operator.Actor.MembershipID, operator.Binding),
		ActionCode: "PER_IDENTITY_EDIT", ObjectKey: "profile:" + in.GetPersonId(), RequestKey: in.GetRequestId(),
		Digest: profileDigest(in.GetPersonId(), in.GetField(), in.GetKind(), in.GetValue(), in.GetReason())}
}

// toIdentityReply 只映射审批定位，不返回敏感引用。
func toIdentityReply(out *directory.ProfileIdentityReply) *api.ProfileIdentityReply {
	return &api.ProfileIdentityReply{State: out.State, CaseId: strconv.FormatInt(out.CaseID, 10), RevisionId: strconv.FormatInt(out.RevisionID, 10),
		RevisionNo: strconv.FormatInt(out.RevisionNo, 10), Version: strconv.FormatInt(out.Version, 10), Generation: out.Generation}
}

// identityReplay 同键同义只回读原回执。
func identityReplay(saved *ent.HcmCommand, out **api.ProfileIdentityReply, err error) error {
	if err != nil {
		return err
	}
	if saved == nil {
		return roles.ErrConflict
	}
	var reply api.ProfileIdentityReply
	if err = json.Unmarshal([]byte(saved.ResultRef), &reply); err != nil {
		return roles.ErrConflict
	}
	*out = &reply
	return nil
}

// ReadProfileCurrent 按人员和业务日回查现行资料，只返回脱敏元数据。
func (s *Platform) ReadProfileCurrent(ctx context.Context, in *api.ProfileCurrentRequest) (*api.ProfileCurrentReply, error) {
	return rosterCall(ctx, s, in, func(access directory.SelfAccess) (*api.ProfileCurrentReply, error) {
		person, err := per.RecordID(in.GetPersonId())
		if err != nil || fmt.Sprint(person) != in.GetPersonId() {
			return nil, roles.ErrInvalid
		}
		day, err := time.Parse(time.DateOnly, in.GetDate())
		if err != nil {
			return nil, roles.ErrInvalid
		}
		out := &api.ProfileCurrentReply{PersonId: in.GetPersonId(), Date: in.GetDate()}
		err = access.Profile(ctx, directory.ProfileTarget{Person: person}, false, func(session *directory.ProfileSession) error {
			rows, err := data.ReadProfileCurrent(ctx, session.Tx(), data.ProfileCurrentQuery{Tenant: int64(access.User.TenantID), Person: person, Day: day})
			if err != nil {
				return err
			}
			out.Items = currentItems(rows)
			return nil
		})
		return out, err
	})
}

// currentItems 回执只含版本定位和固定掩码。
func currentItems(rows []data.ProfileCurrentRow) []*api.ProfileCurrentItem {
	out := make([]*api.ProfileCurrentItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, &api.ProfileCurrentItem{Field: row.Field, Masked: row.Masked, ProfileId: strconv.FormatInt(row.ProfileID, 10),
			Edition: row.Edition, RevisionId: formatPointer(row.RevisionID), CommandId: strconv.FormatInt(row.CommandID, 10),
			ActiveFrom: row.ActiveFrom.Format(time.RFC3339), ActiveUntil: formatTime(row.ActiveUntil)})
	}
	return out
}

// formatPointer 可空修订号只在存在时输出。
func formatPointer(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}

// formatTime 可空失效时刻只在存在时输出。
func formatTime(v *time.Time) string {
	if v == nil {
		return ""
	}
	return v.Format(time.RFC3339)
}
