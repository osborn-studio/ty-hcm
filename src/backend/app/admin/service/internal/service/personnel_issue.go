// 入职发单入口只接受当前选账经办人提交的已保存草稿和一次确认。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// IssuePersonnelEntry 开户、登记、原单和在办由同一个命令事务完成，任何失败保留待发起稿。
func (s *Platform) IssuePersonnelEntry(ctx context.Context, in *api.PersonnelIssueRequest) (result *api.PersonnelIssueReply, failure error) {
	defer protectDraft(&result, &failure)
	if !takePersonnelSlot(personnelSlots) {
		return nil, personnelFailure(errPERBusy)
	}
	defer func() { <-personnelSlots }()
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, personnelFailure(err)
	}
	// 拒绝从查询串或未声明字段注入身份、账号及范围。
	if !draftBody(ctx, in) || !validIssueRequest(in) {
		return nil, personnelFailure(roles.ErrInvalid)
	}
	// 使用与密封安排相同企业的资料密钥，缺失时关闭发单。
	store, err := (SelfPortImpl{Materials: s.Materials}).store(int64(a.TenantID))
	if err != nil {
		return nil, personnelFailure(err)
	}
	access := directory.SelfAccess{Store: s.roles, User: a}
	return draftResult(access.IssueEntry(ctx, in, s.issueSeal, store.Keys.EntryIntent))
}

// validIssueRequest 只接受已保存稿目标、已核登记和必要的发单选择。
func validIssueRequest(q *api.PersonnelIssueRequest) bool {
	if q == nil || q.GetRequestId() == "" || !q.GetConfirmed() || q.GetRegistration() == "" ||
		q.GetLogin() == "" || q.GetName() == "" || q.GetTerms() == nil {
		return false
	}
	return q.GetMode() == "SELF" || q.GetMode() == "PROXY"
}

// issueSeal 用资料服务真实密封安排和代录原因，失败必须回滚开户与登记。
func (s *Platform) issueSeal(ctx context.Context, tx *ent.Tx, id int64, plan directory.EntryIssuePlan) (data.EntryRefs, error) {
	terms := IssuedTerms{Offer: plan.Offer, Proxy: ProxyReason{Kind: plan.Proxy.Kind, Detail: plan.Proxy.Detail}}
	store := s.Materials(plan.Tenant)
	refs, err := terms.Seal(store, plan.Issue)(ctx, tx, id)
	// 只在普通发单路径装配，按原内容重开继续走其独立的复用规则。
	refs.Rehire = &data.RehireCopy{Store: store, Access: plan.Rehire}
	return refs, err
}
