// 算薪责任资料独立双签，按雇主、核算主账、门店和工资组唯一择期。
package perstore

import (
	"context"
	"errors"
	"math/big"
	"strconv"
	"strings"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/roles"
)

// dutyPolicy 复用入职、调动原件中的单成本中心，不接受浏览器代填的责任主体。
type dutyPolicy struct {
	policyArea
	Group     string `json:"group"`     // 核算组
	Payor     string `json:"payor"`     // 发薪方
	Currency  string `json:"currency"`  // 核准币种
	Operator  string `json:"operator"`  // 经营主体
	Legal     string `json:"legal"`     // 法人主体
	Declarant string `json:"declarant"` // 申报主体
	Calendar  string `json:"calendar"`  // 核算日历
	Worksite  string `json:"worksite"`  // 工作地
	Status    string `json:"status"`    // 初始任职状态
	Center    string `json:"center"`    // 成本中心
	Ratio     string `json:"ratio"`     // 全额成本比例
}

// parseDuty 核对单店范围、主体和全额成本。固定精度与工资资料交付一致。
func (s policySpec) parseDuty(raw []byte) (policySpec, error) {
	d := &dutyPolicy{}
	if decode(raw, d) != nil || len(d.Books) != 1 || len(d.Units) != 1 || !keys(d.Group, d.Payor, d.Operator, d.Legal, d.Declarant, d.Calendar, d.Worksite, d.Center) {
		return policySpec{}, roles.ErrInvalid
	}
	if len(d.Currency) != 3 || !uppercasePrefix(d.Currency) || d.Status != "REGULAR" && d.Status != "PROBATION" {
		return policySpec{}, roles.ErrInvalid
	}
	// 不通过浮点容差或截断凑成一。
	amount, err := costRatio(d.Ratio)
	if err != nil || amount.Cmp(big.NewRat(1, 1)) != 0 {
		return policySpec{}, roles.ErrInvalid
	}
	s.duty = d
	return s, nil
}

// DutyRequest 调用方只给业务选择，工资组合原号可由已有业务上下文限定。
type DutyRequest struct {
	Company    string // 实际雇主
	Group      string // 工资组
	PayrollKey string // 可选的工资组合键
}

// DutyFacts 两份原件分别保留版本与日期，任职只有责任字段从资料带出。
type DutyFacts struct {
	EntryProof                   // 已核准的责任字段
	Duty       *ent.HcmPerPolicy // 责任原件
	Payroll    *ent.HcmPerPolicy // 对应工资组合
	Unit       string            // 金额单位
}

// ErrDutyMissing 指导办理人补齐配置，不将原件内容写进错误。
var ErrDutyMissing = errors.New("缺少唯一有效且版本一致的算薪责任资料或工资组合，请联系系统配置人员补齐并由另一人核对")

// scope 在数据库按业务归属匹配，不按客户端键预先排除重复的责任配置。
func (r DutyRequest) scope(kind string, book, org int64) predicate.HcmPerPolicy {
	return func(s *sql.Selector) {
		match := map[string]any{"companyKey": r.Company, "group": r.Group, "subtype": kind, "bookScope": []int64{book}, "orgScope": []int64{org}}
		s.Where(sqljson.ValueContains(s.C(p.FieldSpec), match))
	}
}

// checkDuty 企业锁已持有。同一业务组合只能在原键连续换版，前后版交接由公共发布事务完成。
func (x *policyDesk) checkDuty(d *dutyPolicy) error {
	if !dutyKey(x.key.key) {
		return roles.ErrInvalid
	}
	r := DutyRequest{Company: d.Company, Group: d.Group}
	found, err := x.tx.HcmPerPolicy.Query().Where(p.TenantID(x.Tenant), p.Kind("APPROVAL"), p.State("CONFIRMED"),
		p.PolicyKeyNEQ(x.key.key), r.scope("DUTY", d.Books[0], d.Units[0])).Exist(x.ctx)
	if err != nil {
		return err
	}
	if found {
		return roles.ErrConflict
	}
	return nil
}

// dutyKey 正式责任编号按设计 Q3 采用独立前缀。
func dutyKey(key string) bool {
	id, ok := strings.CutPrefix(key, "duty-")
	return ok && keys(id)
}

// Duty 按同一日期查核准的责任和工资组合。不能只凭工资组合中声明的版本号选中一份。
func (q Lookup) Duty(ctx context.Context, db *ent.Client, r DutyRequest) (*DutyFacts, error) {
	unit, err := strconv.ParseInt(q.Store, 10, 64)
	if err != nil || unit <= 0 || q.Tenant <= 0 || q.Book <= 0 || q.Day.IsZero() || db == nil || !keys(r.Company, r.Group) {
		return nil, roles.ErrInvalid
	}
	a, err := q.dutyRow(ctx, db, r.scope("DUTY", q.Book, unit), "")
	if err != nil {
		return nil, err
	}
	// 组合可能另有单位，调用方已经按受控业务选择时，只在对应政策键内择期。
	b, err := q.dutyRow(ctx, db, r.scope("PAYROLL", q.Book, unit), r.PayrollKey)
	if err != nil {
		return nil, err
	}
	return q.dutyFacts(a, b)
}

// dutyRow 同时核查双命中、完整原件、原始独立核对人和适用范围。
func (q Lookup) dutyRow(ctx context.Context, db *ent.Client, scope predicate.HcmPerPolicy, key string) (*ent.HcmPerPolicy, error) {
	query := db.HcmPerPolicy.Query().Where(p.TenantID(q.Tenant), p.Kind("APPROVAL"), p.State("CONFIRMED"), scope,
		p.ValidFromLTE(q.Day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(q.Day)))
	if key != "" {
		query.Where(p.PolicyKey(key))
	}
	rows, err := query.Order(ent.Asc(p.FieldID)).Limit(2).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, errors.Join(roles.ErrConflict, ErrDutyMissing)
	}
	// 原件键按公共规则重新择期，避免用内容过滤掩盖同键重叠或旧来源。
	row, err := q.PolicyAt(ctx, db, PolicyRead{Kind: "APPROVAL", Key: rows[0].PolicyKey})
	if err != nil {
		return nil, err
	}
	if row.ID != rows[0].ID {
		return nil, roles.ErrConflict
	}
	return row, nil
}

// dutyFacts 只允许核准时指明的责任修订，禁止换版后静默继承旧工资组。
func (q Lookup) dutyFacts(a, b *ent.HcmPerPolicy) (*DutyFacts, error) {
	sa, errA := parseApproval(a.Spec)
	sb, errB := parseApproval(b.Spec)
	d, w := sa.duty, sb.pay
	if errA != nil || errB != nil || !dutyKey(a.PolicyKey) || d == nil || w == nil || d.Payor != w.Payor || d.Currency != w.Currency || w.Responsibility != a.RevisionNo {
		return nil, errors.Join(roles.ErrConflict, ErrDutyMissing)
	}
	// 标识、岗位与到岗证据由调用方按该笔业务另行核实。
	proof := EntryProof{Store: q.Store, Company: d.Company, PayGroup: d.Group, Worksite: d.Worksite, Zone: d.Zone, Calendar: d.Calendar, Status: d.Status,
		Payor: d.Payor, Currency: d.Currency, Operator: d.Operator, Legal: d.Legal, Declarant: d.Declarant, Center: d.Center, Ratio: d.Ratio}
	return &DutyFacts{EntryProof: proof, Duty: a, Payroll: b, Unit: w.Unit}, nil
}
