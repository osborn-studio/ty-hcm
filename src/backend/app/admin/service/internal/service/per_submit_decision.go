// 审批通过须回查指定来源实际核看本修订全套原件的证据，不能以有权限代替。
package service

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/per"
)

// EntryViewKey 限本次任务、代次、实际人及代理双方、授权来源与必看原件版本集合。
type EntryViewKey struct {
	Round  EntryRound  // 冻结任务
	Source EntrySource // 选中的完整资格
}

// EntryViewReceipt 由 0021 按同一 read_key 的三阶段逐件核实，再汇总全套证明。
type EntryViewReceipt struct {
	Key        EntryViewKey // 核看时的范围
	ID         int64        // 留存证明
	Purpose    string       // 仅限本次审批
	Authorized bool         // 每一件均已授准
	Delivered  bool         // 每一件完整返回
	Displayed  bool         // 每一件已确认展示
}

// EntryViews 由原件服务锁内重建当前集合，不能使用请求方的核看标志。
type EntryViews interface {
	// ReadEntryView 仅查当前来源和同代完整证据。
	ReadEntryView(EntryViewKey) (EntryViewReceipt, error)
}

// participant 同一条当前来源即可退回，批准还要另核逐件展示回执。
func (s EntrySubmission) participant(a EntrySource, p EntryPool) bool {
	k := s.Round
	if !s.valid() || k.Task <= 0 || k.Generation <= 0 || s.Review.Stage != "APPROVING" {
		return false
	}
	return p.Checked && p.Round == k && a.Pool > 0 && s.independent(a.By) && slices.Contains(p.Sources, a)
}

// MayApprove 放行只供原审批事务竞争，不能据此创建第二份执行。
func (s EntrySubmission) MayApprove(a EntrySource, p EntryPool, views EntryViews) bool {
	if !s.participant(a, p) || !a.canView() || views == nil {
		return false
	}
	// 已经看过原件，也不可绕过提交后新发生的同名、资料变化和本人异议。
	if !s.rechecked() || !s.Review.checkedItems() {
		return false
	}
	key := EntryViewKey{Round: s.Round, Source: a}
	r, err := views.ReadEntryView(key)
	return err == nil && r.Key == key && r.ID > 0 && r.Purpose == "APPROVAL" && r.Authorized && r.Delivered && r.Displayed
}

// AfterApproval 原审批端提供当前有效授权。新同名只补核，不创建新审批或现场查验。
func (s EntrySubmission) AfterApproval(saved per.ApprovalArchive, current per.ProfileGrant) string {
	k, n := s.Round, s.Names
	if !s.valid() || current.Action != "approveEntry" || !current.Independent(n.Aliases, append([]string{n.Subject}, n.Handlers...)) {
		return "WAIT"
	}
	key := per.ApprovalKey{Tenant: k.Scope.Tenant, Book: k.Scope.Book, Revision: k.Revision, Kind: "PER_ENTRY"}
	if !key.Matches(saved, current) {
		return "WAIT"
	}
	// 这里只恢复补核前的步骤。即使是已批准的原单，实际办理仍应核亲验。
	switch s.Review.Stage {
	case "PENDING_ARRIVAL", "BLOCKED":
		return s.nameStep(s.Review.Stage)
	default:
		return "WAIT"
	}
}
