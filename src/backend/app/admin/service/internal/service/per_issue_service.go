// 手工发起、本人填写和代录沿用同一登记、原单及命令事务。
package service

import (
	"context"
	"regexp"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryDraftRef 直接发起时全部为空，续稿时需完整匹配。
type EntryDraftRef struct {
	Case          int64 // 原单号
	Revision      int64 // 目标修订
	Expected      int64 // 修订版本
	DocketVersion int64 // 已有办理稿版本
}

// ProxyReason 选择原因，其他类别补充具体说明。
type ProxyReason struct {
	Kind   string // 不便使用电脑、暂时无法登录、其他
	Detail string `json:"-"` // 密封前的说明
}

// ManualEntry 只接收手工允许填写的内容，登记对应本人核实结果。
type ManualEntry struct {
	RequestID    string         // 命令请求号
	Registration string         // 已核登记号
	Login        string         // 新开号登录名
	Name         string         // 新开号显示姓名
	Draft        EntryDraftRef  // 未发起稿
	Confirmed    bool           // 再次确认
	Mode         string         // 本人填或代录
	Proxy        ProxyReason    // 代录说明
	Terms        per.EntryTerms `json:"-"` // 待核用工安排
}

// IssueScope 在企业和身份锁内形成，禁止客户端提供。
type IssueScope struct {
	Issue   data.EntryIssue  // 登记、账号、范围及当前稿
	Catalog per.EntryCatalog // 当天可选的组织、工资组及上级
}

// IssuedTerms 仅交同一事务密封，不向命令日志输出。
type IssuedTerms struct {
	Offer per.EntryOffer `json:"-"` // 核准安排
	Proxy ProxyReason    `json:"-"` // 核准代录说明
}

// IssuePort 上游在同一命令事务核权、核主体、查重、核在办冲突并冻结依据。
type IssuePort interface {
	// LockIssue 核当前命令、原单版本及权限，从已核登记取得姓名和登录账号。
	LockIssue(context.Context, *ent.Tx, ManualEntry) (IssueScope, error)
	// SealIssue 密封安排和代录原因，冻结在办范围和相关证据。
	SealIssue(context.Context, *ent.Tx, int64, IssuedTerms) (data.EntryRefs, error)
}

// IssueService 仅在上游命令事务中使用，错误必须回滚。
type IssueService struct {
	Port IssuePort // 已核权限、名册和原单的边界
}

// entryRequest 仅允许可见非空格 ASCII，不进行截断。
var entryRequest = regexp.MustCompile("^[!-~]{1,128}$")

// Issue 直接发起和续稿共用同一受限开户入口。
func (s IssueService) Issue(ctx context.Context, tx *ent.Tx, q ManualEntry) (int64, error) {
	return personnelAction(ctx, func(ctx context.Context) (int64, error) {
		if s.Port == nil || tx == nil || !entryRequest.MatchString(q.RequestID) || !q.Confirmed || q.Registration == "" {
			return 0, roles.ErrInvalid
		}
		k, err := s.Port.LockIssue(ctx, tx, q)
		if err != nil {
			return 0, err
		}
		// 复核服务端已锁范围，再让原单仓储统一开户和投递。
		plan, err := q.resolve(k)
		if err != nil {
			return 0, err
		}
		k.Issue.Mode, k.Issue.Start = q.Mode, plan.Offer.Start
		k.Issue.Registration.AfterVerified = data.AssociateEntry(k.Issue.Registration.Tenant)
		return data.IssueEntry(ctx, tx, k.Issue, func(ctx context.Context, tx *ent.Tx, id int64) (data.EntryRefs, error) {
			return s.Port.SealIssue(ctx, tx, id, plan)
		})
	})
}

// resolve 不能把某员工的已核登记连到另一稿、门店或公司。
func (q ManualEntry) resolve(k IssueScope) (IssuedTerms, error) {
	v := k.Issue
	a := v.Registration
	ref := EntryDraftRef{Case: a.Case, Revision: v.Revision, Expected: v.Expected, DocketVersion: v.DocketVersion}
	if q.Registration != a.Key || v.Store != q.Terms.Store || q.Terms.Company != a.Company || q.Draft != ref {
		return IssuedTerms{}, roles.ErrConflict
	}
	// 不把其他代录人的原因带入本人模式。
	reason, ok := q.Proxy.normal(q.Mode)
	if !ok {
		return IssuedTerms{}, roles.ErrInvalid
	}
	offer, err := q.Terms.Resolve(k.Catalog)
	if err != nil {
		return IssuedTerms{}, err
	}
	return IssuedTerms{Offer: offer, Proxy: reason}, nil
}

// normal 本人填写不得夹带代录信息，选择其他时必须写明原因。
func (r ProxyReason) normal(mode string) (ProxyReason, bool) {
	if mode == "SELF" {
		return r, r == (ProxyReason{})
	}
	if mode != "PROXY" {
		return ProxyReason{}, false
	}
	// 预设原因只保留枚举，其他说明按操作原因上限检查。
	switch r.Kind {
	case "NO_COMPUTER", "NO_LOGIN":
		return r, r.Detail == ""
	case "OTHER":
		detail, ok := per.ProfileText(r.Detail, 500)
		r.Detail = detail
		return r, ok
	default:
		return ProxyReason{}, false
	}
}
