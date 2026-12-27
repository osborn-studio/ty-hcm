// 资料负责人名单只追加和结束任期，主库回执、原因密文和不可变审计同事务。
package directory

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"slices"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	st "go-wind-admin/app/admin/service/internal/data/ent/hcmperstewardship"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ReadStewards 只给具备实际管理资格的当前用户。
func (w Workflow) ReadStewards(ctx context.Context, in *api.StewardQuery) (*api.StewardList, error) {
	return fieldWork(ctx, w, fieldTarget{company: in.GetCompanyKey(), admin: true}, func(s *fieldSession) (*api.StewardList, error) {
		return s.stewards(""), nil
	})
}

// SetStewards 首次设置和后续增撤都提交完整名单，不接受客户端提供有效性。
func (w Workflow) SetStewards(ctx context.Context, in *api.StewardChange) (*api.StewardList, error) {
	q := fieldTarget{company: in.GetCompanyKey(), admin: true, write: true, members: in.GetMemberIds()}
	return fieldWork(ctx, w, q, func(s *fieldSession) (*api.StewardList, error) { return s.designate(in) })
}

// stewards 用有效集合、任期及当前绑定联合防止旧页覆盖。
func (s *fieldSession) stewards(command string) *api.StewardList {
	v := ""
	if len(s.current) > 0 {
		v = orgDigest(s.current, s.active)
	}
	return &api.StewardList{MemberIds: slices.Sorted(maps.Keys(s.active)), Version: v, NeedsBackup: len(s.active) < 2, CommandId: command}
}

// designate 已授权后先检查受理，再核期望版本和自然人集合。
func (s *fieldSession) designate(in *api.StewardChange) (*api.StewardList, error) {
	req := s.fieldRequest("PER_STEWARDS_SET", in.RequestKey, 0, in)
	saved, err := s.prior(req)
	if err != nil {
		return nil, err
	}
	if saved != nil {
		return s.stewards(fmt.Sprint(saved.ID)), nil
	}
	// 整组请求只允许变更 memberIds。
	reason := strings.TrimSpace(in.Reason)
	if in.UpdateMask != "memberIds" || !s.validGroup(reason) {
		return nil, ErrInvalid
	}
	if s.stewards("").Version != in.ExpectedVersion {
		return nil, ErrConflict
	}
	return s.storeStewards(req, reason)
}

// storeStewards 保存后在原事务内重读指定的实际版本和任期。
func (s *fieldSession) storeStewards(req flow.Request, reason string) (*api.StewardList, error) {
	cmd, err := s.record(req, req.ObjectKey, "COMPLETED")
	if err != nil {
		return nil, err
	}
	if err = s.replaceGroup(cmd, reason); err != nil {
		return nil, err
	}
	if err = s.loadStewards(); err != nil {
		return nil, err
	}
	return s.stewards(fmt.Sprint(cmd.ID)), nil
}

// fieldRequest 绑定实际企业、账套、自然人绑定与操作。
func (s *fieldSession) fieldRequest(action, key string, org uint32, in any) flow.Request {
	a := s.Actor
	return flow.Request{TenantID: a.TenantID, BookID: a.BookID, ActorKey: s.personnelActor(s.me.BindingID),
		ActionCode: action, ObjectKey: fieldObject(s.company, org), RequestKey: key, Digest: orgDigest(in)}
}

// fieldObject 只在授权后的请求内解析同一家公司和范围。
func fieldObject(company string, org uint32) string { return "fields:" + orgDigest(company, org) }

// validGroup 拒绝重复成员、不同账号同一自然人和冒用管理员其他账号。
func (s *fieldSession) validGroup(reason string) bool {
	c := stewardChange{actor: s.people[s.Actor.MembershipID], admin: s.config, reason: reason, before: slices.Collect(maps.Values(s.active))}
	// 管理员已有资格也不能借本次指定更换成自己的另一个账号。
	for _, id := range s.members {
		key := s.people[id]
		if key == "" || key == c.actor && s.active[id] != key {
			return false
		}
		c.after = append(c.after, key)
	}
	result := decideStewardChange(c)
	return result.accepted && len(result.editors) == len(s.members)
}

// replaceGroup 先关停被撤及已失效的旧任期，再批量建立新任期。
func (s *fieldSession) replaceGroup(cmd *ent.HcmCommand, reason string) error {
	if err := s.closeGroup(s.revoked(), cmd.ID); err != nil {
		return err
	}
	if err := s.openGroup(cmd); err != nil {
		return err
	}
	ref, err := s.sealReason(cmd, reason)
	if err != nil {
		return err
	}
	data := map[string]any{"before": s.stewards("").MemberIds, "after": s.members, "reasonRef": fmt.Sprint(ref), "companyKey": s.company}
	return s.auditField(cmd, workLog{Receipt: data})
}

// revoked 区分延续任期与撤销后重指。
func (s *fieldSession) revoked() []int64 {
	wanted := map[uint32]bool{}
	for _, id := range s.members {
		wanted[id] = true
	}
	var closeIDs []int64
	for _, old := range s.current {
		id := uint32(old.MemberID)
		if !wanted[id] || s.active[id] == "" {
			closeIDs = append(closeIDs, old.ID)
		}
	}
	return closeIDs
}

// closeGroup 只允许结束当前版本，少更新一条也回滚。
func (s *fieldSession) closeGroup(ids []int64, cmd int64) error {
	if len(ids) == 0 {
		return nil
	}
	n, err := s.Tx.HcmPerStewardship.Update().Where(st.TenantID(int64(s.Actor.TenantID)), st.CompanyKey(s.company),
		st.IDIn(ids...), st.EndedAtIsNil()).SetEndCommandID(cmd).SetEndedAt(s.Now).AddVersion(1).Save(s.ctx)
	if err == nil && n != len(ids) {
		return ErrConflict
	}
	return err
}

// openGroup 保留未变任期，绑定变更必须显式重新指定。
func (s *fieldSession) openGroup(cmd *ent.HcmCommand) error {
	var rows []*ent.HcmPerStewardshipCreate
	for _, id := range s.members {
		if s.active[id] != "" {
			continue
		}
		rows = append(rows, s.Tx.HcmPerStewardship.Create().SetTenantID(cmd.TenantID).SetMemberID(int64(id)).
			SetBindingID(s.team.Members[id].BindingID).SetCompanyKey(s.company).SetActorKey(s.people[id]).SetStartCommandID(cmd.ID))
	}
	if len(rows) == 0 {
		return nil
	}
	return s.Tx.HcmPerStewardship.CreateBulk(rows...).Exec(s.ctx)
}

// sealReason 复用已核准密封设施。无密钥、跨企业和密封失败均回滚。
func (s *fieldSession) sealReason(cmd *ent.HcmCommand, reason string) (int64, error) {
	var vault *per.Envelope
	if facility := perstore.Vault(s.ctx); facility != nil {
		v, err := facility.Writer(s.ctx, s.Tx, cmd.TenantID, "FIELD_REASON")
		if err != nil {
			return 0, err
		}
		vault = v
	}
	// 缺密钥也必须由受控密封器拒绝，不能回退保存说明原文。
	ref := per.SecretRef{Tenant: cmd.TenantID, UID: rand.Text(), Item: "FIELD_REASON", Version: vault.Version()}
	cipher, err := vault.Seal(ref, []byte(reason))
	if err != nil {
		return 0, err
	}
	row, err := s.Tx.HcmPerSecret.Create().SetTenantID(cmd.TenantID).SetCommandID(cmd.ID).SetUID(ref.UID).
		SetItem(ref.Item).SetKeyVersion(ref.Version).SetCipher(cipher).SetDigest(orgDigest(cipher)).Save(s.ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// auditField 企业权限代次、不可变事件和命令一起提交，旧页与下载须重验。
func (s *fieldSession) auditField(cmd *ent.HcmCommand, log workLog) error {
	if _, err := s.log(cmd, cmd.ObjectKey, log); err != nil {
		return err
	}
	return s.Tx.HcmTenantGuard.UpdateOneID(cmd.TenantID).AddVersion(1).Exec(s.ctx)
}
