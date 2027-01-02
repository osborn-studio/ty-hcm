// 配置命令的查看与备齐检查复用企业锁内身份、目录授权和既有规则判定。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	fr "go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	ca "go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	pv "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	se "go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PolicyViewQuery 指定要查看的政策原号或规则键。
type PolicyViewQuery struct {
	PolicyID int64  // 可选，指定政策原号
	Kind     string // 规则类别
	Key      string // 企业内规则键
}

// PolicyVersionSummary 是规则版本的非敏感状态摘要。
type PolicyVersionSummary struct {
	PolicyID int64  `json:"policyId,string"` // 政策原号
	Kind     string `json:"kind"`            // 规则类别
	Key      string `json:"key"`             // 企业内规则键
	Revision int64  `json:"revision,string"` // 修订号
	Version  int64  `json:"version,string"`  // 状态版本
	State    string `json:"state"`           // 核对状态
	From     string `json:"from"`            // 生效首日
	Until    string `json:"until,omitempty"` // 首个不适用日
	Digest   string `json:"digest"`          // 原文摘要
}

// PolicyVersionDetail 是核对前展示的单版摘要与脱敏内容。
type PolicyVersionDetail struct {
	PolicyVersionSummary
	Subtype  string          `json:"subtype,omitempty"`       // 白名单子类
	Company  string          `json:"company,omitempty"`       // 实际业务公司
	Proof    string          `json:"proof,omitempty"`         // 核准依据引用（脱敏）
	Spec     any             `json:"spec,omitempty"`          // 脱敏后的配置内容
	Staffing *PolicyStaffing `json:"staffing,omitempty"`      // 审批规则逐步候选人数
	PostID   int64           `json:"postId,string,omitempty"` // 岗位名册原号，核对通过后才有，编制规则要引用它
}

// PolicyInspection 返回当前有效版、待核版、差异和全部版本摘要。
type PolicyInspection struct {
	Current  *PolicyVersionDetail   `json:"current,omitempty"`  // 当前有效版本
	Pending  *PolicyVersionDetail   `json:"pending,omitempty"`  // 待核版本
	Selected *PolicyVersionDetail   `json:"selected,omitempty"` // 指定原号的非当前非待核版本
	Diff     []PolicyDifference     `json:"diff"`               // 待核版与当前有效版的差异
	DiffBase string                 `json:"diffBase"`           // CURRENT 或 NONE
	Versions []PolicyVersionSummary `json:"versions"`           // 全部版本摘要
}

// ConfigReadinessQuery 指定要检查的公司，空值表示按现有资料推导。
type ConfigReadinessQuery struct {
	Companies []string // 公司键
}

// MissingConfig 定位某家公司缺少的规则或资料。
type MissingConfig struct {
	Code     string `json:"code"`   // 固定缺项代码
	Label    string `json:"label"`  // 业务名称
	Detail   string `json:"detail"` // 规则键或表单等定位信息
	Required bool   `json:"required"`
}

// CompanyReadiness 汇总一家公司是否备齐及缺项。
type CompanyReadiness struct {
	Company string          `json:"company"` // 公司键
	Ready   bool            `json:"ready"`   // 必需规则和资料是否齐全
	Missing []MissingConfig `json:"missing"` // 缺项清单
}

// ConfigReadiness 汇总全部公司的备齐检查结果。
type ConfigReadiness struct {
	Ready     bool               `json:"ready"`     // 所有公司均备齐
	Companies []CompanyReadiness `json:"companies"` // 逐公司结果
}

// ViewPolicy 查看一份规则或资料，并显示待核版与当前有效版的脱敏差异。
func (s SelfAccess) ViewPolicy(ctx context.Context, q PolicyViewQuery) (*PolicyInspection, error) {
	return personnelWork(ctx, s, personnelReadOnly, func(x *workSession) (*PolicyInspection, error) {
		_, r, err := x.policyState(s)
		if err != nil {
			return nil, err
		}
		v, err := x.policyViewer(r, s.User.Admin)
		if err != nil {
			return nil, err
		}
		return x.inspectPolicy(v, q)
	})
}

// CheckConfigReadiness 按公司检查工号、审批、算薪、查重、模板、启用及锁期是否备齐。
func (s SelfAccess) CheckConfigReadiness(ctx context.Context, q ConfigReadinessQuery) (*ConfigReadiness, error) {
	return personnelWork(ctx, s, personnelReadOnly, func(x *workSession) (*ConfigReadiness, error) {
		r, err := s.readinessAccess(x)
		if err != nil {
			return nil, err
		}
		// 配置人员或平台管理员可查看备齐情况，其他账号不暴露配置缺口。
		if !s.User.Admin && !r.hasConfigAccess(false) {
			return nil, roles.ErrForbidden
		}
		return x.sweepReadiness(r, q)
	})
}

// WithConfigAccess 在锁内重核当前登录和配置资格，文件操作只能接收会话企业。
func (s SelfAccess) WithConfigAccess(ctx context.Context, confirmOnly bool, run func(int64) error) error {
	mode := personnelReadOnly
	if confirmOnly {
		mode = personnelWrite
	}
	_, err := personnelWork(ctx, s, mode, func(x *workSession) (*struct{}, error) {
		tenant, err := s.configTenant(x, confirmOnly)
		if err != nil {
			return nil, err
		}
		return &struct{}{}, run(tenant)
	})
	return err
}

// configTenant 管理员按当前平台身份和选账复核，业务账号必须另有配置资格。
func (s SelfAccess) configTenant(x *workSession, confirmOnly bool) (int64, error) {
	if s.User.Admin {
		return int64(s.User.TenantID), identity.RecheckBook(x.ctx, x.Tx.Client(), s.User)
	}
	r, err := s.personnelSnapshot(x.ctx, x.Tx.Client(), x.Now)
	if err != nil {
		return 0, err
	}
	if !r.hasConfigAccess(confirmOnly) {
		return 0, roles.ErrForbidden
	}
	return r.q.Tenant, nil
}

// hasConfigAccess 核当前账号是否拥有任一配置动作的现时授权。
func (r personnelRead) hasConfigAccess(confirmOnly bool) bool {
	items := personnelItems(r.cat)
	for _, row := range r.proof.Rows {
		it, ok := items[row.ItemID]
		if !ok || (it.Action != per.ConfigConfirm && (confirmOnly || it.Action != per.ConfigLoad)) || r.proof.Denied(r.cat, it.ID, row.ObjectID) {
			continue
		}
		if personnelCapability(r.q, it, row) {
			return true
		}
	}
	return false
}

// policyViewer 封装本次查看的授权事实和平台管理资格。
type policyViewer struct {
	aliases map[string]string // 同企业核准的归并关系
	r       personnelRead     // 当前账号与目录快照
	admin   bool              // 平台管理员可查看全部类型
}

// policyViewer 非管理查看必须沿用配置命令的归并事实，链异常不回退到账户键。
func (x *workSession) policyViewer(r personnelRead, admin bool) (policyViewer, error) {
	v := policyViewer{r: r, admin: admin}
	if admin {
		return v, nil
	}
	aliases, err := perstore.PersonnelAliases(x.ctx, x.Tx, r.q.Tenant)
	v.aliases = aliases
	return v, err
}

// independentMaker 归并根双方均有效且不同才可借核对资格查看。
func (v policyViewer) independentMaker(maker string) bool {
	a := perstore.PolicyPerson(v.r.q.Actor, v.aliases)
	b := perstore.PolicyPerson(maker, v.aliases)
	return maker != "" && a != "" && b != "" && a != b
}

// inspectPolicy 生成版本摘要并附上获准查看的详情。
func (x *workSession) inspectPolicy(viewer policyViewer, q PolicyViewQuery) (*PolicyInspection, error) {
	family, err := x.loadPolicyFamily(viewer.r, q)
	if err != nil {
		return nil, err
	}
	makers, err := x.policyMakers(family.rows)
	if err != nil {
		return nil, err
	}
	out := &PolicyInspection{Diff: []PolicyDifference{}, DiffBase: "NONE"}
	// 版本摘要只含状态和摘要，不含正文与人员资料。
	for _, row := range family.rows {
		out.Versions = append(out.Versions, policySummaryOf(row))
	}
	if err = x.attachPolicyDetails(viewer, out, family, makers); err != nil {
		return nil, err
	}
	// 只有待核版存在时才展示与最后已核版的差异。
	if err = x.attachPolicyDiff(out, family); err != nil {
		return nil, err
	}
	return out, nil
}

// policyFamily 固定一个规则键的全部行及本次观察日对应版本。
type policyFamily struct {
	rows    []*ent.HcmPerPolicy
	current *ent.HcmPerPolicy
	pending *ent.HcmPerPolicy
	chosen  *ent.HcmPerPolicy
}

// loadPolicyFamily 读取同键全部版本，按业务日定位唯一当前有效版和唯一待核版。
func (x *workSession) loadPolicyFamily(r personnelRead, q PolicyViewQuery) (*policyFamily, error) {
	kind, key, err := x.policyViewKey(r.q.Tenant, q)
	if err != nil {
		return nil, err
	}
	f, err := x.policyFamilyRows(r.q.Tenant, kind, key)
	if err != nil {
		return nil, err
	}
	if err = f.selectVersions(r.q.Date, q.PolicyID); err != nil {
		return nil, err
	}
	return f, nil
}

// policyViewKey 将原号或规则键解析为同企业内的规则类别和键。
func (x *workSession) policyViewKey(tenant int64, q PolicyViewQuery) (string, string, error) {
	if q.PolicyID > 0 {
		row, err := x.Tx.HcmPerPolicy.Query().Where(p.TenantID(tenant), p.ID(q.PolicyID)).Only(x.ctx)
		if ent.IsNotFound(err) {
			return "", "", roles.ErrNotFound
		}
		if err != nil {
			return "", "", err
		}
		return row.Kind, row.PolicyKey, nil
	}
	if !perstore.ValidPolicyKindKey(q.Kind, q.Key) {
		return "", "", roles.ErrInvalid
	}
	return q.Kind, q.Key, nil
}

// policyFamilyRows 按修订号倒序读取同一规则全部版本。
func (x *workSession) policyFamilyRows(tenant int64, kind, key string) (*policyFamily, error) {
	rows, err := x.Tx.HcmPerPolicy.Query().Where(p.TenantID(tenant), p.Kind(kind), p.PolicyKey(key)).
		Order(ent.Desc(p.FieldRevisionNo, p.FieldID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, roles.ErrNotFound
	}
	return &policyFamily{rows: rows}, nil
}

// selectVersions 选择最后已核版、待核版及指定查看原号，拒绝多个待核版本。
func (f *policyFamily) selectVersions(date string, policyID int64) error {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return roles.ErrInvalid
	}
	for _, row := range f.rows {
		if policyID > 0 && row.ID == policyID {
			f.chosen = row
		}
		// 待核版本不参与业务择期，且同键只能有一个待核版。
		if row.State == "REQUESTED" {
			if f.pending != nil {
				return roles.ErrConflict
			}
			f.pending = row
			continue
		}
		// 查看差异以最后一次已核版本为基准，已到生效日与否由状态和日期说明。
		if (row.State == "LEGACY" || row.State == "CONFIRMED") && f.current == nil {
			f.current = row
		}
	}
	return nil
}

// policyCoversDay 按半开日期区间判断政策是否在当前业务日有效。
func policyCoversDay(row *ent.HcmPerPolicy, day time.Time) bool {
	return !row.ValidFrom.After(day) && (row.ValidUntil == nil || row.ValidUntil.After(day))
}

// policySummaryOf 只输出版本状态，不暴露配置正文和人员键。
func policySummaryOf(row *ent.HcmPerPolicy) PolicyVersionSummary {
	out := PolicyVersionSummary{PolicyID: row.ID, Kind: row.Kind, Key: row.PolicyKey, Revision: row.RevisionNo,
		Version: row.Version, State: row.State, From: row.ValidFrom.Format(time.DateOnly), Digest: row.Digest}
	if row.ValidUntil != nil {
		out.Until = row.ValidUntil.Format(time.DateOnly)
	}
	return out
}

// policyMakers 一次批量读取准备人绑定，供核对权限判断独立性。
func (x *workSession) policyMakers(rows []*ent.HcmPerPolicy) (map[int64]string, error) {
	ids := makerBindingIDs(rows)
	out := map[int64]string{}
	// 旧版没有准备人时不需要读取绑定。
	if len(ids) == 0 {
		return out, nil
	}
	bindings, err := x.Tx.HcmPersonBinding.Query().Where(b.IDIn(ids...)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	for _, binding := range bindings {
		out[binding.ID] = binding.PersonKey
	}
	return out, nil
}

// makerBindingIDs 收集本键全部版本的准备人绑定号。
func makerBindingIDs(rows []*ent.HcmPerPolicy) []int64 {
	ids := []int64{}
	for _, row := range rows {
		// 准备人绑定可空，旧版不参与独立性判断。
		if row.MakerBindingID != nil && !slices.Contains(ids, *row.MakerBindingID) {
			ids = append(ids, *row.MakerBindingID)
		}
	}
	return ids
}

// attachPolicyDetails 为当前、待核和指定原号分别核对查看资格并生成详情。
func (x *workSession) attachPolicyDetails(viewer policyViewer, out *PolicyInspection, f *policyFamily, makers map[int64]string) error {
	seen := map[int64]bool{}
	for _, row := range []*ent.HcmPerPolicy{f.current, f.pending, f.chosen} {
		// 同一版本只生成一份详情，避免当前版本同时作为指定原号重复检查。
		if row == nil || seen[row.ID] {
			continue
		}
		seen[row.ID] = true
		detail, err := x.buildPolicyDetail(viewer, row, makers)
		if err != nil {
			return err
		}
		assignPolicyDetail(out, f, row, detail)
	}
	return nil
}

// assignPolicyDetail 将详情放入当前、待核或指定原号字段。
func assignPolicyDetail(out *PolicyInspection, f *policyFamily, row *ent.HcmPerPolicy, detail *PolicyVersionDetail) {
	if row == f.current {
		out.Current = detail
		return
	}
	if row == f.pending {
		out.Pending = detail
		return
	}
	out.Selected = detail
}

// buildPolicyDetail 核对查看资格并生成脱敏展示内容。
func (x *workSession) buildPolicyDetail(viewer policyViewer, row *ent.HcmPerPolicy, makers map[int64]string) (*PolicyVersionDetail, error) {
	desc, err := perstore.DescribePolicy(row.Kind, row.Spec)
	if err != nil {
		return nil, roles.ErrConflict
	}
	if !viewer.authorize(row, desc, makers[policyMakerBinding(row)]) {
		return nil, roles.ErrForbidden
	}
	spec, err := sanitizePolicySpec(row.Spec)
	if err != nil {
		return nil, roles.ErrConflict
	}
	detail := &PolicyVersionDetail{PolicyVersionSummary: policySummaryOf(row), Subtype: desc.Subtype, Company: desc.Company, Spec: spec}
	// 核准依据引用同样按敏感值规则脱敏后展示。
	if proof, ok := sanitizeValue("proof", row.ApprovalRef).(string); ok {
		detail.Proof = proof
	}
	if desc.Form != "" {
		detail.Staffing = x.policyRowStaffing(row, desc)
	}
	return detail, x.policyPost(row, detail)
}

// policyPost 只有核对通过的岗位名册才有原号，其他规则不填。
func (x *workSession) policyPost(row *ent.HcmPerPolicy, detail *PolicyVersionDetail) error {
	id, err := x.Tx.HcmPerPostVersion.Query().Where(pv.TenantID(row.TenantID), pv.PolicyID(row.ID)).OnlyID(x.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	detail.PostID = id
	return err
}

// policyMakerBinding 返回准备人绑定号，缺失时为零。
func policyMakerBinding(row *ent.HcmPerPolicy) int64 {
	if row.MakerBindingID == nil {
		return 0
	}
	return *row.MakerBindingID
}

// authorize 任一配置准备或核对资格完整覆盖该规则范围即可查看，平台管理员另可查看。
func (v policyViewer) authorize(row *ent.HcmPerPolicy, desc perstore.PolicyDescriptor, maker string) bool {
	if v.admin {
		return true
	}
	if !slices.Contains(desc.Books, v.r.q.Book) {
		return false
	}
	for _, action := range []string{per.ConfigLoad, per.ConfigConfirm} {
		grant := perstore.PolicyGrant{Tenant: v.r.q.Tenant, Book: v.r.q.Book, Actor: v.r.q.Actor, Action: action,
			Kind: row.Kind, Key: row.PolicyKey, Subtype: desc.Subtype, Company: desc.Company, Books: desc.Books, Units: desc.Units}
		// 核对资格须由另一位自然人持有，原准备人不能借其确认。
		if action == per.ConfigConfirm {
			if !v.independentMaker(maker) {
				continue
			}
			grant.Maker = maker
		}
		if v.r.canConfigure(grant) {
			return true
		}
	}
	return false
}

// policyRowStaffing 复用核准时的真实候选人统计，供核对前展示逐步人数。
func (x *workSession) policyRowStaffing(row *ent.HcmPerPolicy, desc perstore.PolicyDescriptor) *PolicyStaffing {
	if desc.Subtype != "APPROVAL" || desc.Form == "" || len(desc.Units) != 1 {
		return nil
	}
	route := perstore.PolicyRoute{Key: row.PolicyKey, Form: desc.Form, Object: desc.Object, Org: desc.Units[0],
		Company: desc.Company, From: row.ValidFrom, Steps: desc.Steps}
	s, _ := x.policyStaffing(route)
	return &s
}

// attachPolicyDiff 只比较当前有效版与待核版，缺少当前版时标注 NONE。
func (x *workSession) attachPolicyDiff(out *PolicyInspection, f *policyFamily) error {
	if f.current == nil || f.pending == nil {
		return nil
	}
	diffs, err := policyDiff(f.current.Spec, f.pending.Spec)
	if err != nil {
		return roles.ErrConflict
	}
	out.Diff, out.DiffBase = diffs, "CURRENT"
	return nil
}

// readiness 按公司核对当前业务日可用的规则和资料。
func (x *workSession) readiness(r personnelRead, q ConfigReadinessQuery) (*ConfigReadiness, error) {
	day, err := time.Parse(time.DateOnly, r.q.Date)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	rows, err := x.policyRows(r.q.Tenant)
	if err != nil {
		return nil, err
	}
	companies, err := x.readinessCompanies(r.q.Tenant, q.Companies, rows)
	if err != nil {
		return nil, err
	}
	facts := effectiveFacts(rows, day, r.q.Book)
	// 管理员保留完整检查，其余账号同时裁剪公司清单与用于消除缺项的事实。
	if !x.subject.Admin {
		return x.scopedReadiness(r, companies, rows, facts)
	}
	return readinessCompaniesResult(companies, r.q.Tenant, r.q.Book, facts), nil
}

// readinessCompaniesResult 逐公司计算缺项，任何缺项都使整体未备齐。
func readinessCompaniesResult(companies []string, tenant, book int64, facts []policyFact) *ConfigReadiness {
	out := &ConfigReadiness{Ready: len(companies) > 0, Companies: make([]CompanyReadiness, 0, len(companies))}
	for _, company := range companies {
		missing := companyMissing(company, tenant, book, facts)
		item := CompanyReadiness{Company: company, Ready: len(missing) == 0, Missing: missing}
		// 任一公司缺少必需项时整体不通过。
		if !item.Ready {
			out.Ready = false
		}
		out.Companies = append(out.Companies, item)
	}
	return out
}

// policyRows 一次读取企业全部政策，避免逐公司循环查询。
func (x *workSession) policyRows(tenant int64) ([]*ent.HcmPerPolicy, error) {
	return x.Tx.HcmPerPolicy.Query().Where(p.TenantID(tenant)).
		Order(ent.Asc(p.FieldKind, p.FieldPolicyKey, p.FieldRevisionNo, p.FieldID)).All(x.ctx)
}

// readinessCompanies 优先采用调用者指定公司，否则从现有资料推导。
func (x *workSession) readinessCompanies(tenant int64, input []string, rows []*ent.HcmPerPolicy) ([]string, error) {
	if len(input) > 0 {
		return checkedCompanies(input)
	}
	set := map[string]bool{}
	// 政策正文中的公司键可作为配置起点。
	for _, row := range rows {
		if company := policyCompanyKey(row.Spec); company != "" {
			set[company] = true
		}
	}
	// 岗位、编制、号段和审批规则补充已登记公司。
	if err := x.addTableCompanies(tenant, set); err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(set)), nil
}

// checkedCompanies 校验调用者指定的公司键并稳定去重。
func checkedCompanies(input []string) ([]string, error) {
	companies := slices.Clone(input)
	for _, company := range companies {
		if !matchKey(company) {
			return nil, roles.ErrInvalid
		}
	}
	slices.Sort(companies)
	return slices.Compact(companies), nil
}

// addTableCompanies 从岗位、编制、号段和审批规则补全现有公司。
func (x *workSession) addTableCompanies(tenant int64, set map[string]bool) error {
	if err := x.addRosterCompanies(tenant, set); err != nil {
		return err
	}
	return x.addFlowCompanies(tenant, set)
}

// addRosterCompanies 从编制、号段和岗位版本补全公司。
func (x *workSession) addRosterCompanies(tenant int64, set map[string]bool) error {
	capacity, err := x.Tx.HcmPerCapacity.Query().Where(ca.TenantID(tenant)).Unique(true).Select(ca.FieldCompanyKey).Strings(x.ctx)
	if err == nil {
		err = addCompanyKeys(set, capacity)
	}
	if err != nil {
		return err
	}
	// 号段记录所属公司。
	series, err := x.Tx.HcmPerSeries.Query().Where(se.TenantID(tenant)).Unique(true).Select(se.FieldCompanyKey).Strings(x.ctx)
	if err == nil {
		err = addCompanyKeys(set, series)
	}
	if err != nil {
		return err
	}
	// 岗位版本保留实际雇主。
	posts, err := x.Tx.HcmPerPostVersion.Query().Where(pv.TenantID(tenant)).Unique(true).Select(pv.FieldCompanyKey).Strings(x.ctx)
	if err == nil {
		err = addCompanyKeys(set, posts)
	}
	return err
}

// addFlowCompanies 从已发布审批规则补全公司。
func (x *workSession) addFlowCompanies(tenant int64, set map[string]bool) error {
	rules, err := x.Tx.HcmFlowRule.Query().Where(fr.TenantID(tenant)).Unique(true).Select(fr.FieldCompanyKey).Strings(x.ctx)
	if err != nil {
		return err
	}
	return addCompanyKeys(set, rules)
}

// addCompanyKeys 只接收合法的公司键。
func addCompanyKeys(set map[string]bool, keys []string) error {
	for _, key := range keys {
		if key == "" {
			continue
		}
		if !matchKey(key) {
			return roles.ErrInvalid
		}
		set[key] = true
	}
	return nil
}

// policyCompanyKey 只读取配置正文顶层的公司键，不解析人员资料。
func policyCompanyKey(raw []byte) string {
	var area struct {
		Company string `json:"companyKey"`
	}
	if json.Unmarshal(raw, &area) != nil {
		return ""
	}
	return area.Company
}

// policyFact 是当前业务日有效且格式合法的政策摘要。
type policyFact struct {
	kind string
	key  string
	desc perstore.PolicyDescriptor
}

// effectiveFacts 只收集当前业务日有效、属于当前账套且通过现有解析器的政策。
func effectiveFacts(rows []*ent.HcmPerPolicy, day time.Time, book int64) []policyFact {
	out := []policyFact{}
	for _, row := range rows {
		if !policyFactEffective(row, day) {
			continue
		}
		desc, err := perstore.DescribePolicy(row.Kind, row.Spec)
		if err != nil || !slices.Contains(desc.Books, book) {
			continue
		}
		out = append(out, policyFact{kind: row.Kind, key: row.PolicyKey, desc: desc})
	}
	return out
}

// policyFactEffective 只有已核或历史有效版参与备齐判断，待核版本不计入。
func policyFactEffective(row *ent.HcmPerPolicy, day time.Time) bool {
	if row.State != "LEGACY" && row.State != "CONFIRMED" {
		return false
	}
	return policyCoversDay(row, day)
}

// configRequirement 是一项按公司核对的规则或资料要求。
type configRequirement struct {
	code    string
	label   string
	detail  string
	kind    string
	subtype string
	company string
	key     string
	form    string
}

// matches 检查政策事实是否满足本项要求且位于当前账套。
func (r configRequirement) matches(f policyFact, book int64) bool {
	if f.kind != r.kind || !slices.Contains(f.desc.Books, book) {
		return false
	}
	// 查重规则不限子类，其他各项都要对上。
	if r.subtype != "" && f.desc.Subtype != r.subtype {
		return false
	}
	if r.company != "" && f.desc.Company != r.company {
		return false
	}
	if r.key != "" && f.key != r.key {
		return false
	}
	return r.form == "" || f.desc.Form == r.form
}

// companyMissing 逐项列出公司缺少的规则或资料。
func companyMissing(company string, tenant, book int64, facts []policyFact) []MissingConfig {
	out := make([]MissingConfig, 0)
	for _, req := range configRequirements(company, tenant) {
		if !hasPolicyFact(facts, req, book) {
			out = append(out, MissingConfig{Code: req.code, Label: req.label, Detail: req.detail, Required: true})
		}
	}
	return out
}

// hasPolicyFact 判断是否存在满足要求的有效政策。
func hasPolicyFact(facts []policyFact, req configRequirement, book int64) bool {
	return slices.ContainsFunc(facts, func(f policyFact) bool { return req.matches(f, book) })
}

// configRequirements 组合基础规则、审批规则和资料清单。
func configRequirements(company string, tenant int64) []configRequirement {
	reqs := baseRequirements(company, tenant)
	for _, form := range flow.PersonnelForms() {
		reqs = append(reqs, configRequirement{code: "APPROVAL_" + form, label: approvalLabel(form),
			detail: "form:" + form, kind: "APPROVAL", subtype: "APPROVAL", company: company, form: form})
	}
	return append(reqs, materialRequirements(company)...)
}

// baseRequirements 返回编号、查重和入职导入模板要求。
func baseRequirements(company string, tenant int64) []configRequirement {
	personKey := fmt.Sprintf("person-no-%d", tenant)
	return []configRequirement{
		{code: "NUMBER_STAFF", label: "公司工号规则", detail: "staff-no-" + company, kind: "NUMBER", subtype: "STAFF", company: company, key: "staff-no-" + company},
		{code: "NUMBER_PERSON", label: "内部人员编号规则", detail: personKey, kind: "NUMBER", subtype: "PERSON", key: personKey},
		{code: "MATCH", label: "查重规则", detail: "company:" + company, kind: "MATCH", company: company},
		{code: "TEMPLATE_ENTRY", label: "入职导入模板", detail: "template:ENTRY", kind: "TEMPLATE", subtype: "ENTRY", company: company},
	}
}

// materialRequirements 返回算薪、启用日期和锁定期资料要求。
func materialRequirements(company string) []configRequirement {
	return []configRequirement{
		{code: "PAYROLL", label: "算薪资料", detail: "subtype:PAYROLL", kind: "APPROVAL", subtype: "PAYROLL", company: company},
		{code: "ENABLE", label: "启用日期", detail: "subtype:ENABLE", kind: "APPROVAL", subtype: "ENABLE", company: company},
		{code: "LOCK", label: "锁定期资料", detail: "subtype:LOCK", kind: "APPROVAL", subtype: "LOCK", company: company},
	}
}

// approvalLabel 返回审批表单的业务显示名称。
func approvalLabel(form string) string {
	labels := map[string]string{"entry": "入职审批规则", "term": "异动审批规则", "transfer": "调动审批规则",
		"secondment": "支援兼职审批规则", "exit": "离职审批规则", "resolution": "身份更正审批规则", "history": "历史采用审批规则"}
	if label := labels[form]; label != "" {
		return label
	}
	return strings.TrimSpace(form) + "审批规则"
}
