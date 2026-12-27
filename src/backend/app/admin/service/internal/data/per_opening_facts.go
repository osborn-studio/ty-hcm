// 在册补缺只在已持人员锁的启用事务内读现值、在职、号史和在办事实。
package data

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	pay "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// OpeningFactQuery 由已持企业锁的启用核对传入，只读本企业现值和在职事实。
type OpeningFactQuery struct {
	Tenant    int64       // 企业
	Person    int64       // 现存人员主键
	Root      string      // 已核当前根键
	Keys      *SecretKeys // 当前企业资料密钥
	At        time.Time   // 锁内办理时刻
	Companies []string    // 本次名单涉及的公司
}

// LoadOpeningFacts 填充在册补缺所需的现值、在职、号史和在办事实。
func LoadOpeningFacts(ctx context.Context, tx *ent.Tx, q OpeningFactQuery, g *perstore.OpeningGroup) error {
	if tx == nil || q.valid() != nil || g == nil {
		return roles.ErrInvalid
	}
	profile, err := q.openingProfile(ctx, tx)
	if err != nil {
		return err
	}
	active, err := q.openingActive(ctx, tx)
	if err != nil {
		return err
	}
	history, err := q.openingHistory(ctx, tx)
	if err != nil {
		return err
	}
	matters, err := q.openingMatters(ctx, tx)
	if err != nil {
		return err
	}
	g.Profile, g.Active, g.History, g.Matters = profile, active, history, matters
	return nil
}

// valid 拒绝缺企业、缺主体、缺密钥或未取锁内时刻的查询。
func (q OpeningFactQuery) valid() error {
	if q.Tenant <= 0 || q.Person <= 0 || q.Root == "" || q.Keys == nil || q.At.IsZero() {
		return roles.ErrInvalid
	}
	return nil
}

// openingProfile 读取当前共用值引用，缺失项保持空串以表示补缺。
func (q OpeningFactQuery) openingProfile(ctx context.Context, tx *ent.Tx) (perstore.OpeningProfile, error) {
	rows, err := tx.HcmPerProfile.Query().Where(p.TenantID(q.Tenant), p.PersonID(q.Person), p.ActiveUntilIsNil(),
		p.FieldCodeIn("NAME", "PHONE", "ID", "CARD"), p.ActiveFromLTE(q.At)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil {
		return perstore.OpeningProfile{}, err
	}
	secrets, err := q.profileSecrets(ctx, tx, rows)
	if err != nil {
		return perstore.OpeningProfile{}, err
	}
	var out perstore.OpeningProfile
	refs := map[string]*string{"NAME": &out.Name, "PHONE": &out.Phone, "ID": &out.Document, "CARD": &out.Card}
	seen := map[string]bool{}
	for _, row := range rows {
		ref, e := q.profileRef(row, currentProfileSecret(row, secrets))
		if e != nil || refs[row.FieldCode] == nil || seen[row.FieldCode] {
			return perstore.OpeningProfile{}, roles.ErrConflict
		}
		seen[row.FieldCode] = true
		*refs[row.FieldCode] = ref
	}
	return out, nil
}

// profileSecrets 批量加载现值密文，禁止逐行查询。
func (q OpeningFactQuery) profileSecrets(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerProfile) (map[int64]*ent.HcmPerSecret, error) {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.SecretID != nil {
			ids = append(ids, *row.SecretID)
		}
	}
	out := map[int64]*ent.HcmPerSecret{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := tx.HcmPerSecret.Query().Where(s.TenantID(q.Tenant), s.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range list {
		out[row.ID] = row
	}
	return out, nil
}

// profileSecret 缺密文引用的现值不能被当成已核事实。
func currentProfileSecret(row *ent.HcmPerProfile, secrets map[int64]*ent.HcmPerSecret) *ent.HcmPerSecret {
	if row.SecretID == nil {
		return nil
	}
	return secrets[*row.SecretID]
}

// profileRef 解码单项现值并生成等值引用，未经校验一律拒绝。
func (q OpeningFactQuery) profileRef(row *ent.HcmPerProfile, secret *ent.HcmPerSecret) (string, error) {
	if secret == nil || secret.Item != row.FieldCode || secret.Cipher == nil || secret.EraseState != "OPEN" || secret.PurgedAt != nil {
		return "", roles.ErrConflict
	}
	plain, err := q.Keys.verify(secret)
	defer clear(plain)
	if err != nil {
		return "", roles.ErrConflict
	}
	switch row.FieldCode {
	case "ID":
		if secret.Marker == nil || *secret.Marker == "" {
			return "", roles.ErrConflict
		}
		return *secret.Marker, nil
	case "CARD":
		return q.cardRef(plain)
	default:
		return OpeningProfileRef(q.Keys, row.FieldCode, plain)
	}
}

// cardRef 将已存的开户行和卡号按与名单相同的规范化方式比较。
func (q OpeningFactQuery) cardRef(plain []byte) (string, error) {
	var card struct {
		Name   string `json:"name"`   // 开户银行
		Number string `json:"number"` // 银行卡号
	}
	if json.Unmarshal(plain, &card) != nil {
		return "", roles.ErrConflict
	}
	return OpeningCardRef(q.Keys, card.Name, card.Number)
}

// openingActive 重算完整在职范围、主岗门店和现行待遇引用。
func (q OpeningFactQuery) openingActive(ctx context.Context, tx *ent.Tx) ([]perstore.OpeningWork, error) {
	uses, err := LockProfileWorks(ctx, tx, ProfileWorkQuery{Tenant: q.Tenant, Person: q.Person, At: q.At})
	if err != nil {
		return nil, err
	}
	ids := activeIDs(uses)
	segs, err := q.activeSegments(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	pays, err := q.activePays(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]perstore.OpeningWork, 0, len(uses))
	for _, use := range uses {
		row, err := q.activeWork(ctx, tx, use, segs[use.Work], pays[use.Work])
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// activeIDs 只取一次在职工作中的编号供批量查询。
func activeIDs(uses []ProfileUse) []int64 {
	ids := make([]int64, len(uses))
	for i, v := range uses {
		ids[i] = v.Work
	}
	return ids
}

// activeSegments 批量读当前主岗，重复主岗不能任取其一。
func (q OpeningFactQuery) activeSegments(ctx context.Context, tx *ent.Tx, ids []int64) (map[int64]*ent.HcmPerSegment, error) {
	rows, err := tx.HcmPerSegment.Query().Where(g.TenantID(q.Tenant), g.EmploymentIDIn(ids...), g.Kind("PRIMARY"), g.ReplacedByIsNil(),
		g.ValidFromLTE(q.At), g.Or(g.ValidUntilIsNil(), g.ValidUntilGT(q.At))).Order(ent.Asc(g.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]*ent.HcmPerSegment{}
	for _, row := range rows {
		if out[row.EmploymentID] != nil {
			return nil, roles.ErrConflict
		}
		out[row.EmploymentID] = row
	}
	return out, nil
}

// activePays 批量读当下待遇版，缺版保持空值以便补缺。
func (q OpeningFactQuery) activePays(ctx context.Context, tx *ent.Tx, ids []int64) (map[int64]*ent.HcmPerPay, error) {
	rows, err := tx.HcmPerPay.Query().Where(pay.TenantID(q.Tenant), pay.EmploymentIDIn(ids...), pay.ReplacedByIsNil(),
		pay.ValidFromLTE(q.At), pay.Or(pay.ValidUntilIsNil(), pay.ValidUntilGT(q.At))).Order(ent.Asc(pay.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]*ent.HcmPerPay{}
	for _, row := range rows {
		if out[row.EmploymentID] != nil {
			return nil, roles.ErrConflict
		}
		out[row.EmploymentID] = row
	}
	return out, nil
}

// activeWork 组合一份在职范围与当前待遇引用。
func (q OpeningFactQuery) activeWork(ctx context.Context, tx *ent.Tx, use ProfileUse, seg *ent.HcmPerSegment, row *ent.HcmPerPay) (perstore.OpeningWork, error) {
	if seg == nil || seg.OrgID <= 0 {
		return perstore.OpeningWork{}, roles.ErrConflict
	}
	ref, err := q.workPayRef(ctx, tx, row)
	if err != nil {
		return perstore.OpeningWork{}, err
	}
	area := per.ActionArea{Book: use.Book, Company: use.Company, Store: strconv.FormatInt(seg.OrgID, 10)}
	return perstore.OpeningWork{Work: use.Work, Area: area, Pay: ref}, nil
}

// workPayRef 待遇缺失返回空值，存在时按工资组、单位、政策版和金额比较。
func (q OpeningFactQuery) workPayRef(ctx context.Context, tx *ent.Tx, row *ent.HcmPerPay) (string, error) {
	if row == nil {
		return "", nil
	}
	secret, err := tx.HcmPerSecret.Query().Where(s.TenantID(q.Tenant), s.ID(row.AmountID), s.Item("SALARY")).Only(ctx)
	if err != nil || secret.Cipher == nil || secret.EraseState != "OPEN" || secret.PurgedAt != nil {
		return "", roles.ErrConflict
	}
	plain, err := q.Keys.verify(secret)
	defer clear(plain)
	if err != nil {
		return "", roles.ErrConflict
	}
	return OpeningPayRef(q.Keys, OpeningPayTerms{Group: row.PayGroup, Currency: row.Currency, Unit: row.UnitKey, Policy: row.PolicyID, Amount: string(plain)})
}

// openingHistory 批量读目标公司号主及工作使用段，保留原号期间。
func (q OpeningFactQuery) openingHistory(ctx context.Context, tx *ent.Tx) ([]perstore.StaffWork, error) {
	companies := uniqueCompanies(q.Companies)
	if len(companies) == 0 {
		return nil, roles.ErrInvalid
	}
	owners, err := tx.HcmPerStaffOwner.Query().Where(o.TenantID(q.Tenant), o.CompanyKeyIn(companies...)).Order(ent.Asc(o.FieldID)).All(ctx)
	if err != nil || len(owners) == 0 {
		return nil, err
	}
	uses, err := q.staffUses(ctx, tx, owners)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*ent.HcmPerStaffOwner{}
	for _, row := range owners {
		byID[row.ID] = row
	}
	out := make([]perstore.StaffWork, 0, len(uses))
	for _, row := range uses {
		owner := byID[row.OwnerID]
		if owner == nil {
			return nil, roles.ErrConflict
		}
		out = append(out, staffWork(owner, row))
	}
	return out, nil
}

// staffUses 号史只取未替代的工作主号用途，保留有效期。
func (q OpeningFactQuery) staffUses(ctx context.Context, tx *ent.Tx, owners []*ent.HcmPerStaffOwner) ([]*ent.HcmPerStaffUse, error) {
	ids := make([]int64, len(owners))
	for i, v := range owners {
		ids[i] = v.ID
	}
	return tx.HcmPerStaffUse.Query().Where(u.TenantID(q.Tenant), u.OwnerIDIn(ids...), u.Role("WORK"), u.ReplacedByIsNil()).
		Order(ent.Asc(u.FieldOwnerID), ent.Asc(u.FieldValidFrom), ent.Asc(u.FieldID)).All(ctx)
}

// staffWork 将一条工作主号用途映射成号史判断输入。
func staffWork(owner *ent.HcmPerStaffOwner, use *ent.HcmPerStaffUse) perstore.StaffWork {
	until := ""
	if use.ValidUntil != nil {
		until = use.ValidUntil.Format(time.DateOnly)
	}
	period := orgfacts.Period{From: use.ValidFrom.Format(time.DateOnly), Until: until}
	return perstore.StaffWork{TenantID: owner.TenantID, Company: owner.CompanyKey, Root: owner.SubjectKey,
		OriginalSubject: owner.SubjectKey, Number: owner.StaffNo, Period: period, Confirmed: use.ValidUntil != nil}
}

// uniqueCompanies 保序去空公司键，避免重复查询。
func uniqueCompanies(rows []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if row != "" && !seen[row] {
			seen[row] = true
			out = append(out, row)
		}
	}
	return out
}

// openingMatters 载入同人在职及在办入职，名单采用前须先行复核。
func (q OpeningFactQuery) openingMatters(ctx context.Context, tx *ent.Tx) ([]per.Matter, error) {
	jobs, err := tx.HcmPerEmployment.Query().Where(e.TenantID(q.Tenant), e.PersonID(q.Person)).Order(ent.Asc(e.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]per.Matter, 0, len(jobs)+1)
	for _, job := range jobs {
		out = append(out, workMatter(q.Root, job))
	}
	return q.appendActiveDockets(ctx, tx, out)
}

// workMatter 只报已生效工作事实，原号补缺仍由号史规则核对。
func workMatter(root string, job *ent.HcmPerEmployment) per.Matter {
	until := ""
	if job.ValidUntil != nil {
		until = job.ValidUntil.Format(time.DateOnly)
	}
	period := orgfacts.Period{From: job.ValidFrom.Format(time.DateOnly), Until: until}
	return per.Matter{Tenant: job.TenantID, Subject: root, ID: job.ID, Kind: "WORK", Stage: "EFFECTIVE", Company: job.EmployerKey, Period: period}
}

// appendActiveDockets 在办入职仍阻止名单送核与采用。
func (q OpeningFactQuery) appendActiveDockets(ctx context.Context, tx *ent.Tx, out []per.Matter) ([]per.Matter, error) {
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.SubjectKey(q.Root), d.Kind("ENTRY"),
		d.StageIn("ISSUED", "PENDING", "RETURNED", "WITHDRAWN", "BLOCKED", "UNKNOWN", "APPROVED")).Order(ent.Asc(d.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	day := q.At.Format(time.DateOnly)
	for _, row := range rows {
		if row.CompanyKey == "" || row.CaseID <= 0 {
			return nil, roles.ErrConflict
		}
		out = append(out, per.Matter{Tenant: q.Tenant, Subject: q.Root, ID: row.CaseID, Kind: "ENTRY", Stage: row.Stage,
			Company: row.CompanyKey, Period: orgfacts.Period{From: day}})
	}
	return out, nil
}
