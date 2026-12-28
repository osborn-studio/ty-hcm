// 整个工资组按原件类别批量回查，不在按人切片时查库。
package perstore

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
)

// OpeningPayrollSources 单次预览各段的原始核准来源，缺失与不匹配都不能降级。
type OpeningPayrollSources struct {
	tenant   int64                            // 当前已授权企业
	groups   map[int64]*ent.HcmPerGroup       // 启用组
	lines    map[int64]*ent.HcmPerImportLine  // 原件
	reviews  map[int64]*ent.HcmPerReview      // 核准决定
	evidence map[int64]*ent.HcmPerEvidence    // 原始双人授权记录
	posts    map[int64]*ent.HcmPerPostVersion // 主岗
	policies map[int64]*ent.HcmPerPolicy      // 各类核准政策
}

// LoadOpeningPayroll 按实际标识收集引用，错误正文由片内拒绝，库错误中止预览。
func LoadOpeningPayroll(ctx context.Context, db *ent.Client, tenant int64, rows []*ent.HcmPerBasis) (*OpeningPayrollSources, error) {
	a := &OpeningPayrollSources{tenant: tenant, groups: map[int64]*ent.HcmPerGroup{}, lines: map[int64]*ent.HcmPerImportLine{}, reviews: map[int64]*ent.HcmPerReview{},
		evidence: map[int64]*ent.HcmPerEvidence{}, posts: map[int64]*ent.HcmPerPostVersion{}, policies: map[int64]*ent.HcmPerPolicy{}}
	for _, row := range rows {
		f, err := readOpeningFacts(row)
		if err != nil || f.Tenant != tenant {
			continue
		}
		a.groups[f.Group], a.lines[f.Line], a.reviews[f.Review] = nil, nil, nil
		a.posts[f.Post], a.policies[f.Policy], a.policies[f.Enable] = nil, nil, nil
	}
	if len(a.groups) == 0 {
		return a, nil
	}
	// 所有查询独立约束企业，解析出的标识不能改变租户范围。
	if err := a.loadGroup(ctx, db); err != nil {
		return nil, err
	}
	if err := a.loadReview(ctx, db); err != nil {
		return nil, err
	}
	return a, a.loadPolicy(ctx, db)
}

// openingIDs 相同政策和组只读一次，保持确定顺序。
func openingIDs[T any](m map[int64]*T) []int64 { return slices.Sorted(maps.Keys(m)) }

// loadGroup 必须已经整体采用，单独通过某一份审批还不能发薪。
func (a *OpeningPayrollSources) loadGroup(ctx context.Context, db *ent.Client) error {
	groups, err := db.HcmPerGroup.Query().Where(g.TenantID(a.tenant), g.IDIn(openingIDs(a.groups)...), g.State("APPLIED")).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range groups {
		a.groups[row.ID] = row
	}
	// 只读源行的业务关联，工号和其他资料不进入依据。
	lines, err := db.HcmPerImportLine.Query().Where(l.TenantID(a.tenant), l.IDIn(openingIDs(a.lines)...), l.State("APPLIED")).
		Select(l.FieldID, l.FieldGroupID, l.FieldBookID, l.FieldCompanyKey, l.FieldRevisionID, l.FieldReviewID, l.FieldItemID, l.FieldCaseID, l.FieldCommandID, l.FieldBatchID).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range lines {
		a.lines[row.ID] = row
	}
	return nil
}

// loadReview 通过核准记录的证据主键回查授权和各镜像来源。
func (a *OpeningPayrollSources) loadReview(ctx context.Context, db *ent.Client) error {
	reviews, err := db.HcmPerReview.Query().Where(r.TenantID(a.tenant), r.IDIn(openingIDs(a.reviews)...), r.Kind("REVIEW"), r.State("APPROVED"), r.Verdict("APPROVED"), r.ProofIDNotNil()).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range reviews {
		a.reviews[row.ID] = row
		a.evidence[*row.ProofID] = nil
	}
	// 其他类型的回执不可代替核对人对该行的授权。
	evidence, err := db.HcmPerEvidence.Query().Where(e.TenantID(a.tenant), e.IDIn(openingIDs(a.evidence)...), e.EventKey("REVIEW")).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range evidence {
		a.evidence[row.ID] = row
	}
	return nil
}

// loadPolicy 历史政策以批准日的原版本为准，不能用最新版本倒推。
func (a *OpeningPayrollSources) loadPolicy(ctx context.Context, db *ent.Client) error {
	posts, err := db.HcmPerPostVersion.Query().Where(v.TenantID(a.tenant), v.IDIn(openingIDs(a.posts)...)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range posts {
		a.posts[row.ID] = row
	}
	// 不取草稿、已作废或旧目录政策。
	policies, err := db.HcmPerPolicy.Query().Where(p.TenantID(a.tenant), p.IDIn(openingIDs(a.policies)...), p.Kind("APPROVAL"), p.State("CONFIRMED"), p.VoidedAtIsNil()).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range policies {
		a.policies[row.ID] = row
	}
	return nil
}
