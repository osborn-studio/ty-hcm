// 各轴以真实修订、批准状态和唯一生效凭据为准，禁止从请求中的“已核准”标志推断。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	effect "go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// salaryRevision 同一不可变来源只能有一笔同账生效结果。
type salaryRevision struct {
	book    int64  // 批准原账
	version int64  // 原单实际版本
	digest  string // 受控生效依据
}

// sourceBooks 批量收集实际生效账套。同一修订不能挂靠多本账。
func (x *monthSources) sourceBooks() map[int64]int64 {
	books := map[int64]int64{x.work.job.RevisionID: x.work.job.OriginBookID}
	for _, v := range x.terms {
		books[v.RevisionID] = v.OriginBookID
	}
	for _, v := range x.rates {
		books[v.RevisionID] = v.OriginBookID
	}
	for _, v := range x.main {
		books[v.RevisionID] = v.OriginBookID
	}
	// 账套只对涉及本月的主号取证，旧别号仅供授权搜索。
	for _, a := range x.work.main {
		if a.Period.From < x.span.Until && (a.Period.Until == "" || a.Period.Until > x.span.From) {
			books[a.Revision] = x.work.books[a.ID]
		}
	}
	return books
}

// loadProofs 不加载原单正文。被撤回、未实际生效或跨账的修订一律拒绝。
func (x *monthSources) loadProofs() error {
	books := x.sourceBooks()
	ids := make([]int64, 0, len(books))
	for id := range books {
		ids = append(ids, id)
	}
	rows, err := x.db.HcmRevision.Query().Where(rev.TenantID(x.Tenant), rev.IDIn(ids...), rev.ApprovalState("APPROVED")).
		Select(rev.FieldID, rev.FieldBookID, rev.FieldVersion).All(x.ctx)
	if err != nil {
		return err
	}
	if err := x.indexProofs(rows, books); err != nil {
		return err
	}
	return x.loadReceipts(ids)
}

// indexProofs 待核原单即使已有写入痕迹也不能作为正式版本。
func (x *monthSources) indexProofs(rows []*ent.HcmRevision, books map[int64]int64) error {
	if len(rows) != len(books) {
		return roles.ErrConflict
	}
	x.proofs = map[int64]salaryRevision{}
	for _, r := range rows {
		if r.BookID != books[r.ID] || r.Version < 1 {
			return roles.ErrConflict
		}
		x.proofs[r.ID] = salaryRevision{book: r.BookID, version: r.Version}
	}
	return nil
}

// loadReceipts 同账套的生效记录是必要条件，重复记录不能相互抵消。
func (x *monthSources) loadReceipts(ids []int64) error {
	rows, err := x.db.HcmPerEffect.Query().Where(effect.TenantID(x.Tenant), effect.RevisionIDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return roles.ErrConflict
	}
	// 每张批准原单限一份真实生效凭据，不能用数量相同的重复凭据替补。
	for _, v := range rows {
		a := x.proofs[v.RevisionID]
		if a.book != v.BookID || a.digest != "" || !payrollExportDigest(v.Digest) || v.ExecutionID < 1 || v.ResultRef == "" {
			return roles.ErrConflict
		}
		a.digest = orgDigest(v.ID, v.ExecutionID, v.Digest, v.ResultRef)
		x.proofs[v.RevisionID] = a
	}
	return x.validSources()
}

// validSources 原号、工作和主岗必须分别与本身的原单同账。
func (x *monthSources) validSources() error {
	if x.proofs[x.work.job.RevisionID].book != x.work.job.OriginBookID {
		return roles.ErrConflict
	}
	for _, v := range x.main {
		if x.proofs[v.RevisionID].book != v.OriginBookID {
			return roles.ErrConflict
		}
	}
	for _, a := range x.work.main {
		if a.Period.From < x.span.Until && (a.Period.Until == "" || a.Period.Until > x.span.From) && x.proofs[a.Revision].book != x.work.books[a.ID] {
			return roles.ErrConflict
		}
	}
	return nil
}

// addTerm 工作轴只追加，行号、原单版和生效依据一并参与摘要。
func (x *monthSources) addTerm(v *ent.HcmPerTerm) error {
	a := x.proofs[v.RevisionID]
	if v.OriginBookID != a.book || v.ProofRef == "" || v.ValueKey == "" {
		return roles.ErrConflict
	}
	span := rosterSpan(v.ValidFrom, v.ValidUntil)
	axis := PayAxis{ID: v.ID, Revision: v.RevisionID, Version: a.version, Name: v.Axis, Value: v.ValueKey, Period: perroll.Window{From: span.From, Until: span.Until}}
	axis.Digest = orgDigest(x.Tenant, x.Job, v.ID, v.RevisionID, a.book, a.version, a.digest, v.ProofRef, v.Axis, v.ValueKey, span)
	x.Axes = append(x.Axes, axis)
	return nil
}

// addRates 每项待遇的期间独立核验。工资政策取同一期间相交的实际主店。
func (x *monthSources) addRates() error {
	for _, v := range x.rates {
		span := rosterSpan(v.ValidFrom, v.ValidUntil)
		a := x.proofs[v.RevisionID]
		if v.OriginBookID != a.book || v.AmountID < 1 {
			return roles.ErrConflict
		}
		r := PayRate{ID: v.ID, Revision: v.RevisionID, AmountID: v.AmountID, Period: perroll.Window{From: span.From, Until: span.Until}}
		terms, digest, err := x.payTerms(v, r.Period)
		if err != nil {
			return err
		}
		r.Terms = terms
		x.Rates = append(x.Rates, r)
		// 切片保留核准政策与生效材料，不包含工资原文。
		x.bindRate(v, digest)
	}
	return nil
}

// bindRate 政策和原件摘要随对应工资版固化，不能把相邻待遇的金额引用写进本片。
func (x *monthSources) bindRate(v *ent.HcmPerPay, digest string) {
	for n, axis := range x.Axes {
		if axis.Name == "PAY_BASIS" && axis.Value == payrollID(v.ID) {
			x.Axes[n].Digest = orgDigest(axis.Digest, v.ID, v.PolicyID, v.RevisionID, x.proofs[v.RevisionID].digest, digest)
		}
	}
}

// payTerms 只接受一种明确的核算组合，逐个实际交集重读公司的核准工资组。
func (x *monthSources) payTerms(v *ent.HcmPerPay, period perroll.Window) (PayTerms, string, error) {
	var found PayTerms
	var digest string
	for _, post := range x.Posts {
		// 仅使用已与实际主岗一一核实的责任范围。
		span, ok := rosterClip(orgfacts.Period(x.span), orgfacts.Period(period), orgfacts.Period(post.Period))
		if !ok || post.Kind != "PRIMARY" {
			continue
		}
		// 同月换店而不调薪时，所有涉及门店仍须获准。
		t, d, err := x.checkedPay(v, post, perroll.Window(span))
		if err != nil || digest != "" && (digest != d || t != found) {
			return PayTerms{}, "", roles.ErrConflict
		}
		found, digest = t, d
	}
	if digest == "" {
		return PayTerms{}, "", roles.ErrConflict
	}
	return found, digest, nil
}

// policyBook 同一待遇可能跨交接日。逐片核唯一主账，签发本账天数时必须使用本账核权。
func (x *monthSources) policyBook(post PayPost, span perroll.Window) (int64, error) {
	parts, err := perroll.Parts(x.Month, span, post.bounds(nil))
	if err != nil {
		return 0, err
	}
	var book int64
	for _, part := range parts {
		// 全段归别账时按实际责任账核原组合，不能套用请求账套。
		id, err := perroll.Primary(part, post.Books)
		if err != nil {
			return 0, err
		}
		if book == 0 || id == x.Book {
			book = id
		}
	}
	return book, nil
}

// checkedPay 实际审批的公司、账套、门店、时区、组合和期间必须同时覆盖本次片段。
func (x *monthSources) checkedPay(v *ent.HcmPerPay, post PayPost, span perroll.Window) (PayTerms, string, error) {
	book, err := x.policyBook(post, span)
	if err != nil {
		return PayTerms{}, "", err
	}
	// 只替换择期时的实际主账，仍从库内原主岗取得办理门店。
	q := perstore.Lookup{Tenant: x.Tenant, Day: payrollTime(span.From), Book: book, Store: payrollStore(x.main[post.ID])}
	policy, err := perstore.ReadPayrollPolicy(x.ctx, x.db, q, x.policies[v.PolicyID])
	if err != nil {
		return PayTerms{}, "", err
	}
	if policy.Company != x.work.job.EmployerKey || policy.Zone != x.Zone || policy.Until != "" && policy.Until < span.Until {
		return PayTerms{}, "", roles.ErrConflict
	}
	if policy.Group != v.PayGroup || policy.Unit != v.UnitKey || policy.Currency != v.Currency {
		return PayTerms{}, "", roles.ErrConflict
	}
	return PayTerms{Group: policy.Group, Payor: policy.Payor, Unit: policy.Unit, Currency: policy.Currency}, policy.Digest, nil
}
