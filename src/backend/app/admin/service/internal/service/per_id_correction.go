// 身份修正复核与审批前后分流，不在此实现审批或上传。
package service

import (
	"slices"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// IdentityChecks 由已核附件、本人、查重和证件期限产生的服务端依据。
type IdentityChecks struct {
	ProofRef     int64  // 对应本次修订的证明
	Verified     bool   // 已核证件及本人
	MatchClear   bool   // 已排除他人或同名冲突
	DocumentName bool   // 证件姓名及改名证明已核
	Holder       bool   // 持卡人已重核
	EffectiveDay string // 当地生效日
	ValidThrough string // 证件最后有效日
	ExpiryProof  int64  // 已过期时另行核实凭据
}

// identityCorrection 姓名和证件单独核实且只提交，不能修改现值。
func (s ProfileService) identityCorrection(w ProfileWrite) (ProfileWrite, error) {
	checks := w.Scope.Checks
	if checks.ProofRef <= 0 || !checks.MatchClear {
		return ProfileWrite{}, roles.ErrConflict
	}
	w.Decision = "SUBMIT"
	// 同时核实名下在用卡和改名证明。
	if w.Field == "NAME" {
		value, ok := per.ProfileText(w.Value, 120)
		if !ok || !checks.Holder || !checks.DocumentName {
			return ProfileWrite{}, roles.ErrInvalid
		}
		w.Value = value
		return w, nil
	}
	return s.correctDocument(w)
}

// correctDocument 办理时重新核实号码、类型与有效期。
func (s ProfileService) correctDocument(w ProfileWrite) (ProfileWrite, error) {
	checks := w.Scope.Checks
	number, err := per.BusinessKey(w.Value)
	if err != nil || w.Field != "ID" || !checks.Verified || !checks.inDate() || !s.validDocument(w.Kind, number) {
		return ProfileWrite{}, roles.ErrInvalid
	}
	w.Value = number
	return w, nil
}

// inDate 日期按属地日比较，截止当天仍有效。
func (c IdentityChecks) inDate() bool {
	day, err := time.Parse(time.DateOnly, c.EffectiveDay)
	if err != nil {
		return false
	}
	until, err := time.Parse(time.DateOnly, c.ValidThrough)
	return err == nil && (!until.Before(day) || c.ExpiryProof > 0)
}

// validDocument 居民身份证本地核位数、出生日期及校验码，其他号码走已核类型规则。
func (s ProfileService) validDocument(kind, number string) bool {
	if kind != "CN_ID" {
		return kind != "" && s.Rules.DocumentAllowed(kind, number)
	}
	if len(number) != 18 || !per.ProfileDigits(number[:17]) {
		return false
	}
	if _, err := time.Parse("20060102", number[6:14]); err != nil {
		return false
	}
	weights := [...]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	total := 0
	// 末位 X 兼容小写，不能按数字转换丢掉前零。
	for i, w := range weights {
		total += int(number[i]-'0') * w
	}
	return strings.ToUpper(number[17:]) == string("10X98765432"[total%11])
}

// ProfileDecision 只解释审批侧核准状态，APPROVED 须重验原实际审批人。
type ProfileDecision struct {
	Field    string              // 申请字段
	Stage    string              // 审批或执行阶段
	Frozen   ProfileContext      // 提交冻结依据
	Current  ProfileContext      // 锁内复验
	Approver per.ProfileGrant    // 本步处理人完整授权
	Archive  per.ApprovalArchive // 已持久化的批准回执
}

// Next 审批中原依据变化退回，已批不得换人套用，未明先查。
func (p ProfileDecision) Next() string {
	if p.Stage == "UNKNOWN" {
		return "QUERY"
	}
	if p.Field != "NAME" && p.Field != "ID" {
		return "REJECT"
	}
	valid := p.Frozen.unchanged(p.Current, profileAction(p.Field))
	independent := p.Current.independent(p.Approver, "approve")
	// 已批后不能通过重派修改核准依据。
	if p.Stage == "APPROVED" {
		if !valid || !independent || !p.originalApprover() {
			return "BLOCKED"
		}
		return "APPLY"
	}
	return p.review(valid, independent)
}

// originalApprover 对照原单的已批准修订，任何缺项、查无或替换均停办。
func (p ProfileDecision) originalApprover() bool {
	f, c := p.Frozen, p.Current
	key := per.ApprovalKey{Tenant: f.Tenant, Book: f.Book, Revision: f.Revision, Kind: p.Field}
	return f.Tenant == c.Tenant && f.Book == c.Book && f.Revision == c.Revision && key.Matches(p.Archive, p.Approver)
}

// review 在审修改有依据变化则退回，单纯审批人失权由上游重查池。
func (p ProfileDecision) review(valid, independent bool) string {
	if p.Stage != "REVIEW" {
		return "REJECT"
	}
	if !valid {
		return "RETURNED"
	}
	if !independent {
		return "RECHECK_POOL"
	}
	return "APPROVE"
}

// unchanged 只比较经办和依赖事实，审批池失权另行处理。
func (k ProfileContext) unchanged(now ProfileContext, action string) bool {
	old, current := k.Submitter, now.Submitter
	return k.Subject == now.Subject && k.Basis == now.Basis && k.Profile == now.Profile && k.Checks == now.Checks &&
		!now.EntrySubmitted && k.allows(action) && now.allows(action) && slices.Equal(k.Works, now.Works) &&
		old.Member == current.Member && old.Binding == current.Binding && old.Actor == current.Actor &&
		old.Principal == current.Principal && old.Authority == current.Authority
}

// independent 双方各自覆盖所有工作且按代理和别名回避。
func (k ProfileContext) independent(g per.ProfileGrant, action string) bool {
	excluded := []string{k.Subject, k.Submitter.Actor}
	if k.Submitter.Principal != "" {
		excluded = append(excluded, k.Submitter.Principal)
	}
	return g.Covers(action, k.Works) && g.Independent(k.Aliases, excluded)
}
