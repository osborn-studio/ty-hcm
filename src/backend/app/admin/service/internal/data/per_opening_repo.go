// 名单送核及采用在调用方事务内一次回查企业原号。不分配、不占号，也不伪造已用预留。
package data

import (
	"context"
	"errors"
	"maps"
	"slices"

	// 企业号主、标识及核准序列。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// OpeningNumbers 只从一个已独立核对的人组取公司与原号，每家公司恰好一项。
type OpeningNumbers struct {
	Tenant   int64             // 企业
	Person   string            // 归根后主体
	Original map[string]string // 公司到原号的映射
}

// CheckOpeningNumbers 受影响公司必须交核号事务处理，核清在办结果及余额后才能采用。
func CheckOpeningNumbers(ctx context.Context, tx *ent.Tx, q OpeningNumbers) ([]string, error) {
	keys, err := q.companies()
	if err != nil {
		return nil, err
	}
	if err = lockStaffTenant(ctx, tx, q.Tenant); err != nil {
		return nil, err
	}
	return q.inspect(ctx, tx, keys)
}

// inspect 企业锁内批量查证原号。
func (q OpeningNumbers) inspect(ctx context.Context, tx *ent.Tx, keys []string) ([]string, error) {
	// 原号所有者和标识持有人分别核实，不能因一表为空而跳过另一表。
	owners, err := q.owners(ctx, tx, keys)
	if err != nil {
		return nil, err
	}
	ids, err := q.identifiers(ctx, tx, keys)
	if err != nil {
		return nil, err
	}
	if err = q.verify(ctx, tx, openingOwners{owners, ids}); err != nil {
		return nil, err
	}
	return q.raised(ctx, tx, keys)
}

// companies 对输入键逐一核原样，保留前导零。
func (q OpeningNumbers) companies() ([]string, error) {
	if len(q.Original) == 0 || !openingKey(q.Person) {
		return nil, orgfacts.ErrInvalid
	}
	keys := make([]string, 0, len(q.Original))
	for company, no := range q.Original {
		if !openingKey(company) || !openingKey(no) {
			return nil, orgfacts.ErrInvalid
		}
		keys = append(keys, company)
	}
	slices.Sort(keys)
	return keys, nil
}

// openingKey 只收经预检规范化的文本。
func openingKey(s string) bool {
	k, err := per.BusinessKey(s)
	return err == nil && k == s
}

// owners 原册即使尚未建正式人员也要核首位号主。
func (q OpeningNumbers) owners(ctx context.Context, tx *ent.Tx, keys []string) (map[string]bool, error) {
	rows, err := tx.HcmPerStaffOwner.Query().Where(hcmperstaffowner.TenantID(q.Tenant),
		hcmperstaffowner.CompanyKeyIn(keys...), hcmperstaffowner.StaffNoIn(slices.Collect(maps.Values(q.Original))...)).Select(hcmperstaffowner.FieldCompanyKey, hcmperstaffowner.FieldStaffNo,
		hcmperstaffowner.FieldSubjectKey).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	// 同一号在另一公司并非同人。
	aliases := map[string]bool{}
	for _, v := range rows {
		if q.Original[v.CompanyKey] == v.StaffNo && v.SubjectKey != q.Person {
			aliases[v.SubjectKey] = true
		}
	}
	return aliases, nil
}

// identifiers 只取尚未被正式替代的 STAFF，保留已离职员工的号码。
func (q OpeningNumbers) identifiers(ctx context.Context, tx *ent.Tx, keys []string) (map[int64]bool, error) {
	rows, err := tx.HcmPerIdentifier.Query().Where(hcmperidentifier.TenantID(q.Tenant), hcmperidentifier.Kind("STAFF"),
		hcmperidentifier.NamespaceIn(keys...), hcmperidentifier.ValueKeyIn(slices.Collect(maps.Values(q.Original))...), hcmperidentifier.ReplacedByIsNil()).Select(hcmperidentifier.FieldNamespace,
		hcmperidentifier.FieldValueKey, hcmperidentifier.FieldPersonID).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	// 命中的公司和号码必须成对相等。
	ids := map[int64]bool{}
	for _, v := range rows {
		if q.Original[v.Namespace] == v.ValueKey {
			ids[v.PersonID] = true
		}
	}
	return ids, nil
}

// openingOwners 一次比对全部命中原号的主体。
type openingOwners struct {
	aliases map[string]bool // 与当前根不同的首位号主
	ids     map[int64]bool  // 全部标识持有人
}

// verify 复用 0030 企业内单级归根和同一原账核定，合法别名不改挂。
func (q OpeningNumbers) verify(ctx context.Context, tx *ent.Tx, o openingOwners) error {
	if len(o.aliases) == 0 && len(o.ids) == 0 {
		return nil
	}
	k := staffIdentity{tenant: q.Tenant, owner: q.Person, current: q.Person}
	root, err := k.root(ctx, tx)
	if err != nil {
		return err
	}
	if err = k.matches(ctx, tx, root, o.ids); err != nil || len(o.aliases) == 0 {
		return err
	}
	return q.verifyAliases(ctx, tx, root, o)
}

// verifyAliases 别名只能指向已核实的当前根。
func (q OpeningNumbers) verifyAliases(ctx context.Context, tx *ent.Tx, root *ent.HcmPerPerson, o openingOwners) error {
	names := slices.Collect(maps.Keys(o.aliases))
	n, err := tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(q.Tenant), hcmperperson.OriginBookID(root.OriginBookID),
		hcmperperson.State("MERGED"), hcmperperson.CanonicalID(root.ID), hcmperperson.PersonKeyIn(names...)).Count(ctx)
	if err != nil || n == len(names) {
		return err
	}
	return orgfacts.ErrConflict
}

// raised 不根据无序列或非标格式臆造流水。只返回须先核上限的公司。
func (q OpeningNumbers) raised(ctx context.Context, tx *ent.Tx, keys []string) ([]string, error) {
	series, err := tx.HcmPerSeries.Query().Where(hcmperseries.TenantID(q.Tenant), hcmperseries.CompanyKeyIn(keys...)).
		Order(hcmperseries.ByCompanyKey()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	var companies []string
	for _, s := range series {
		if !perstore.StaffHistoryCovered(s.Prefix, s.VerifiedMax, []string{q.Original[s.CompanyKey]}) {
			companies = append(companies, s.CompanyKey)
		}
	}
	return companies, nil
}

// OpeningAttempt 由 0058 的组回执、各账套同一次核对及最新权限事实共同还原。
type OpeningAttempt struct {
	Group   perstore.OpeningGroup // 一个真实业务组
	Status  string                // 锁内回查原尝试状态
	Verdict string                // 经独立核对的本组意见
}

// InspectOpening 仅给出持锁期间的判定，读取器必须沿用当前事务并先核原组权限。
func InspectOpening(ctx context.Context, tx *ent.Tx, tenant int64, read func() (OpeningAttempt, error)) (perstore.OpeningDecision, error) {
	if read == nil {
		return perstore.OpeningDecision{}, orgfacts.ErrInvalid
	}
	if err := lockStaffTenant(ctx, tx, tenant); err != nil {
		return perstore.OpeningDecision{}, err
	}
	// 在同一事务视图重读真实组，不借用上次请求里的身份。
	a, err := read()
	if err != nil {
		return perstore.OpeningDecision{}, err
	}
	if a.Group.Review.Tenant != tenant || a.Group.Current.Group < 1 {
		return perstore.OpeningDecision{}, orgfacts.ErrForbidden
	}
	return a.check(ctx, tx)
}

// check 用全组原号复查。异人退组，改变最大流水则先重核，数据库异常不猜结果。
func (a OpeningAttempt) check(ctx context.Context, tx *ent.Tx) (perstore.OpeningDecision, error) {
	// 已采用或未明只回查，不能用现况追改。
	d := a.Group.Decide(a.Status, a.Verdict)
	if d.Action != "APPLY" {
		return d, nil
	}
	return a.inspectNumbers(ctx, tx, d)
}

// inspectNumbers 只检查通过独立核对且尚未写入的组。
func (a OpeningAttempt) inspectNumbers(ctx context.Context, tx *ent.Tx, d perstore.OpeningDecision) (perstore.OpeningDecision, error) {
	q := OpeningNumbers{Tenant: a.Group.Review.Tenant, Person: a.Group.Review.Person, Original: map[string]string{}}
	for _, row := range a.Group.Rows {
		q.Original[row.Area.Company] = row.Number
	}
	raised, err := CheckOpeningNumbers(ctx, tx, q)
	if errors.Is(err, orgfacts.ErrConflict) {
		return perstore.OpeningDecision{Action: "RETURN", Group: d.Group}, nil
	}
	if err != nil {
		return perstore.OpeningDecision{}, err
	}
	// 上限改变不等同于确认用尽，名单核实清楚才能继续。
	if len(raised) > 0 {
		return perstore.OpeningDecision{Action: "RECHECK", Group: d.Group, Recheck: raised}, nil
	}
	return d, nil
}
