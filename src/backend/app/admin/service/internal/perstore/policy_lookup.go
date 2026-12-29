// 对外共用择期只接受完整的历史引用或明确的新业务。两类用途不能混用。
package perstore

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PolicyRead 旧读的三个引用值必须来自服务端已核准原件。新写三个字段均留空。
type PolicyRead struct {
	Kind     string // 规则类型
	Key      string // 范围内的稳定键
	ID       int64  // 原政策号
	Revision int64  // 冻结的修订号
	Digest   string // 冻结的原文摘要
}

// PolicyAt 按半开区间先确定唯一版本，再检查用途与独立核准。
func (q Lookup) PolicyAt(ctx context.Context, db *ent.Client, r PolicyRead) (*ent.HcmPerPolicy, error) {
	scope := policyScope{q.Tenant, r.Kind, r.Key}
	if db == nil || q.Book < 1 || q.Day.IsZero() || !scope.valid() {
		return nil, roles.ErrInvalid
	}
	row, err := q.uniquePolicy(ctx, db, r)
	if err != nil {
		return nil, err
	}
	// 仅在确定唯一版本之后才核对人员身份和用途。
	v, err := readPolicyVersion(ctx, db, row)
	if err != nil {
		return nil, err
	}
	if err = q.allowPolicy(r, v, policyContext{ctx, db, q.Tenant, q.Book}); err != nil {
		return nil, err
	}
	return row, nil
}

// uniquePolicy 按企业、业务键和日期取至多两个候选，足以识别双命中。
func (q Lookup) uniquePolicy(ctx context.Context, db *ent.Client, r PolicyRead) (*ent.HcmPerPolicy, error) {
	rows, err := db.HcmPerPolicy.Query().Where(p.TenantID(q.Tenant), p.Kind(r.Kind), p.PolicyKey(r.Key), p.StateIn("LEGACY", "CONFIRMED"),
		p.ValidFromLTE(q.Day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(q.Day))).Order(ent.Asc(p.FieldID)).Limit(2).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, roles.ErrNotFound
	}
	// 不用引用过滤候选，否则可能把重复命中掩盖成唯一命中。
	if len(rows) != 1 {
		return nil, roles.ErrConflict
	}
	return rows[0], nil
}

// readPolicyVersion 旧版只核原依据，正式核准件同时核对原始双人身份。
func readPolicyVersion(ctx context.Context, db *ent.Client, row *ent.HcmPerPolicy) (policyVersion, error) {
	v := storedVersion(row)
	// 旧版原件仍按原读取路径处理。
	if row.State == "LEGACY" {
		return v, nil
	}
	return v.withReview(ctx, db, row)
}

// withReview 批量读取核准双方的原始身份，不用当前别名替换。
func (v policyVersion) withReview(ctx context.Context, db *ent.Client, row *ent.HcmPerPolicy) (policyVersion, error) {
	if row.MakerBindingID == nil || row.CheckerBindingID == nil || row.DecisionAt == nil {
		return policyVersion{}, roles.ErrConflict
	}
	// 绑定即使已经结束也保留原自然人和账号的审计身份。
	pair, err := db.HcmPersonBinding.Query().Where(b.IDIn(*row.MakerBindingID, *row.CheckerBindingID)).Order(ent.Asc(b.FieldID)).All(ctx)
	if err != nil {
		return policyVersion{}, err
	}
	if len(pair) != 2 || pair[0].UserID == pair[1].UserID {
		return policyVersion{}, roles.ErrConflict
	}
	v.maker, v.checker = pair[0].PersonKey, pair[1].PersonKey
	return v, nil
}

// allowPolicy 旧读必须精确匹配冻结摘要，新写还要验证已核准的实际范围。
func (q Lookup) allowPolicy(r PolicyRead, v policyVersion, check policyContext) error {
	selectDay := policySelection{scope: v.scope, day: q.Day.Format(time.DateOnly), approvedRead: policyRef{r.ID, r.Revision}}
	selectDay.newWrite = r.ID == 0 && r.Revision == 0 && r.Digest == ""
	if _, err := selectDay.selectVersion([]policyVersion{v}); err != nil {
		return err
	}
	if !selectDay.newWrite && v.digest != r.Digest {
		return roles.ErrForbidden
	}
	if v.state == "LEGACY" {
		return nil
	}
	return q.authorizedScope(v, check, selectDay.newWrite)
}

// authorizedScope 在同一企业内也不得把另一账套或另一门店的授权拿来套用。
func (q Lookup) authorizedScope(v policyVersion, check policyContext, newWrite bool) error {
	spec, err := parsePolicy(v.scope.kind, []byte(v.spec))
	unit, parseErr := strconv.ParseInt(q.Store, 10, 64)
	if err != nil || parseErr != nil || !slices.Contains(spec.Books, q.Book) || !slices.Contains(spec.Units, unit) {
		return roles.ErrForbidden
	}
	if newWrite {
		return check.scope(spec.policyArea, q.Day)
	}
	return nil
}

// CheckApprovalRule 新送审在企业锁内核对唯一核准原件、签署身份、摘要和对应签发版本。
func (q Lookup) CheckApprovalRule(ctx context.Context, db *ent.Client, rule flow.Rule) error {
	row, err := q.PolicyAt(ctx, db, PolicyRead{Kind: "APPROVAL", Key: q.Key})
	if errors.Is(err, roles.ErrNotFound) || errors.Is(err, roles.ErrForbidden) || errors.Is(err, roles.ErrConflict) || errors.Is(err, roles.ErrInvalid) {
		return flow.ErrConflict
	}
	if err != nil {
		return err
	}
	// 用原签发逻辑还原表单、组织和节点，避免只凭同名同版借用核准。
	s, err := parseApproval(row.Spec)
	if err != nil || s.route == nil || row.VoidedAt != nil || row.RevisionNo != q.Version {
		return flow.ErrConflict
	}
	loc, err := time.LoadLocation(s.Zone)
	if err != nil || !sameApprovalRule(rule, s.route.window(row, loc)) {
		return flow.ErrConflict
	}
	return nil
}

// sameApprovalRule 日期端点按同一时刻比较，节点按签发顺序比较。
func sameApprovalRule(got, want flow.Rule) bool {
	return got.TenantID == want.TenantID && got.BookID == want.BookID && got.CompanyKey == want.CompanyKey &&
		got.BusinessCode == want.BusinessCode && got.FormKey == want.FormKey && slices.Equal(got.Scope, want.Scope) &&
		slices.Equal(got.Nodes, want.Nodes) && got.Start.Equal(want.Start) && got.End.Equal(want.End)
}

// storedVersion 单份与批量核验使用同一持久化依据。
func storedVersion(row *ent.HcmPerPolicy) policyVersion {
	v := policyVersion{scope: policyScope{row.TenantID, row.Kind, row.PolicyKey}, ref: policyRef{row.ID, row.RevisionNo},
		state: row.State, period: orgfacts.Period{From: row.ValidFrom.Format(time.DateOnly)},
		spec: string(row.Spec), digest: row.Digest, approvalRef: row.ApprovalRef}
	if row.ValidUntil != nil {
		v.period.Until = row.ValidUntil.Format(time.DateOnly)
	}
	return v
}
