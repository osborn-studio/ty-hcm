// 在册补缺只在已持人员锁的启用事务内读现值、在职、号史和在办事实。
package data

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	book "go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	pay "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/orgclock"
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

// openingFactsData 同一锁内装载的现值、在职、号史和在办四组事实。
type openingFactsData struct {
	profile perstore.OpeningProfile // 共用资料引用
	active  []perstore.OpeningWork  // 完整在职范围
	history []perstore.StaffWork    // 原号归属与工作段
	matters []per.Matter            // 在办及已生效工作
}

// LoadOpeningActive 只读已在册人员的完整在职范围，供跨账套双人授权先核全部公司。
func LoadOpeningActive(ctx context.Context, tx *ent.Tx, q OpeningFactQuery) ([]perstore.OpeningWork, error) {
	if tx == nil || q.Tenant <= 0 || q.Person <= 0 || q.Root == "" || q.Keys == nil || q.At.IsZero() {
		return nil, roles.ErrInvalid
	}
	return q.openingActive(ctx, tx)
}

// LoadOpeningFacts 填充在册补缺所需的现值、在职、号史和在办事实。
func LoadOpeningFacts(ctx context.Context, tx *ent.Tx, q OpeningFactQuery, g *perstore.OpeningGroup) error {
	if tx == nil || q.valid() != nil || g == nil {
		return roles.ErrInvalid
	}
	f, err := q.loadFacts(ctx, tx)
	if err != nil {
		return err
	}
	// 四类事实在同一锁内交付，任何一类失败都不采用部分结果。
	g.Profile, g.Active, g.History, g.Matters = f.profile, f.active, f.history, f.matters
	return nil
}

// loadFacts 逐项读取四组事实，任一项失败整组返回。
func (q OpeningFactQuery) loadFacts(ctx context.Context, tx *ent.Tx) (openingFactsData, error) {
	var out openingFactsData
	var err error
	// 先核资料现值、在职范围、原号历史和在办事项，再交给判定层。
	if out.profile, err = q.openingProfile(ctx, tx); err != nil {
		return openingFactsData{}, err
	}
	if out.active, err = q.openingActive(ctx, tx); err != nil {
		return openingFactsData{}, err
	}
	if out.history, err = q.openingHistory(ctx, tx); err != nil {
		return openingFactsData{}, err
	}
	if out.matters, err = q.openingMatters(ctx, tx); err != nil {
		return openingFactsData{}, err
	}
	return out, nil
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
	// 逐项核对当前值引用，缺失字段留空交给补缺差额处理。
	return q.profileRefs(rows, secrets)
}

// profileRefs 把四类现值密文转换为可比较引用，重复或未知字段一律拒绝。
func (q OpeningFactQuery) profileRefs(rows []*ent.HcmPerProfile, secrets map[int64]*ent.HcmPerSecret) (perstore.OpeningProfile, error) {
	var out perstore.OpeningProfile
	refs := map[string]*string{"NAME": &out.Name, "PHONE": &out.Phone, "ID": &out.Document, "CARD": &out.Card}
	seen := map[string]bool{}
	for _, row := range rows {
		// 同字段只能有一条现行版本，值引用由密文校验后生成。
		ref, err := q.profileRef(row, currentProfileSecret(row, secrets))
		if err != nil || refs[row.FieldCode] == nil || seen[row.FieldCode] {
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
	// 一次批量取回全部当前密文行，再按主键建索引。
	list, err := tx.HcmPerSecret.Query().Where(s.TenantID(q.Tenant), s.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range list {
		out[row.ID] = row
	}
	return out, nil
}

// currentProfileSecret 缺密文引用的现值不能被当成已核事实。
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
	// 现值密文先完整验读，再按字段生成引用。
	plain, err := q.Keys.verify(secret)
	defer clear(plain)
	if err != nil {
		return "", roles.ErrConflict
	}
	switch row.FieldCode {
	case "ID":
		// 补录须兼容入职发单与启用模板的居民身份证类型。
		if secret.Marker == nil || *secret.Marker == "" {
			return "", roles.ErrConflict
		}
		return q.openingDocumentRef(*secret.Marker, plain)
	case "CARD":
		// 银行卡按开户行和卡号规范化比较。
		return q.cardRef(plain)
	default:
		// 姓名和手机号按同一用途派生引用。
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

// activeTables 一次批量读取的在职主岗、待遇和工资密文表。
type activeTables struct {
	segs    map[int64]*ent.HcmPerSegment // 当前主岗
	pays    map[int64]*ent.HcmPerPay     // 当前待遇，缺失为空
	secrets map[int64]*ent.HcmPerSecret  // 按待遇金额编号索引的工资密文
}

// openingActive 重算完整在职范围、主岗门店和现行待遇引用。
func (q OpeningFactQuery) openingActive(ctx context.Context, tx *ent.Tx) ([]perstore.OpeningWork, error) {
	uses, err := LockProfileWorks(ctx, tx, ProfileWorkQuery{Tenant: q.Tenant, Person: q.Person, At: q.At})
	if err != nil {
		return nil, err
	}
	scope, err := q.activeDays(ctx, tx, uses)
	if err != nil {
		return nil, err
	}
	return q.activeRows(ctx, tx, uses, scope)
}

// activeRows 主岗、待遇和密文分别批量装载，不在循环中访问数据库。
func (q OpeningFactQuery) activeRows(ctx context.Context, tx *ent.Tx, uses []ProfileUse, scope openingDays) ([]perstore.OpeningWork, error) {
	segs, err := q.activeSegments(ctx, tx, scope)
	if err != nil {
		return nil, err
	}
	// 只有存在现职时才需要继续读取待遇版和金额密文。
	pays, err := q.activePays(ctx, tx, scope)
	if err != nil {
		return nil, err
	}
	// 一次取回全部缺薪或现薪金额密文，交给内存比对。
	secrets, err := q.activePaySecrets(ctx, tx, pays)
	if err != nil {
		return nil, err
	}
	// 批量表交给逐份在职核对，不再逐行查询数据库。
	return q.activeWorks(uses, activeTables{segs: segs, pays: pays, secrets: secrets})
}

// openingDays 由锁内的实际办理时刻和各在职账套时区确定，主岗与待遇共用。
type openingDays struct {
	ids  []int64          // 全部工作
	days map[int64]string // 每个账套的当地业务日
}

// activeDays 一次取齐各工作账套，避免数据库所在时区改变日期比较。
func (q OpeningFactQuery) activeDays(ctx context.Context, tx *ent.Tx, uses []ProfileUse) (openingDays, error) {
	var scope openingDays
	var books []int64
	for _, use := range uses {
		scope.ids = append(scope.ids, use.Work)
		books = append(books, use.Book)
	}
	days, err := q.bookDays(ctx, tx, books)
	days.ids = scope.ids
	return days, err
}

// bookDays 同一锁内时刻按每份事实的来源账套换算业务日。
func (q OpeningFactQuery) bookDays(ctx context.Context, tx *ent.Tx, books []int64) (openingDays, error) {
	scope := openingDays{days: map[int64]string{}}
	rows, err := tx.HcmBook.Query().Where(book.TenantID(q.Tenant), book.IDIn(books...)).All(ctx)
	if err != nil {
		return scope, err
	}
	// 账套缺失或时区不合法时不推定任何工作已失效。
	for _, row := range rows {
		scope.days[row.ID], err = orgclock.Day(q.At, row.TimeZone)
		if err != nil {
			return scope, err
		}
	}
	return scope, nil
}

// current 雇佣、主岗和待遇都以账套日的半开区间为准。
func (s openingDays) current(book int64, from time.Time, until *time.Time) (bool, error) {
	day := s.days[book]
	if day == "" {
		return false, roles.ErrConflict
	}
	return day >= from.Format(time.DateOnly) && (until == nil || day < until.Format(time.DateOnly)), nil
}

// activeWorks 逐份组合在职范围与现行待遇引用。
func (q OpeningFactQuery) activeWorks(uses []ProfileUse, tables activeTables) ([]perstore.OpeningWork, error) {
	out := make([]perstore.OpeningWork, 0, len(uses))
	for _, use := range uses {
		// 每份现职对应唯一主岗门店和当前待遇。
		row, err := q.activeWork(use, tables)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// activeSegments 批量读当前主岗，重复主岗不能任取其一。
func (q OpeningFactQuery) activeSegments(ctx context.Context, tx *ent.Tx, scope openingDays) (map[int64]*ent.HcmPerSegment, error) {
	rows, err := tx.HcmPerSegment.Query().Where(g.TenantID(q.Tenant), g.EmploymentIDIn(scope.ids...), g.Kind("PRIMARY"), g.ReplacedByIsNil()).Order(ent.Asc(g.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]*ent.HcmPerSegment{}
	for _, row := range rows {
		// 只采用该账套当日的有效版本。
		current, err := scope.current(row.OriginBookID, row.ValidFrom, row.ValidUntil)
		if err != nil {
			return nil, err
		}
		if !current {
			continue
		}
		// 同一工作存在两段当前主岗时停止判断。
		if out[row.EmploymentID] != nil {
			return nil, roles.ErrConflict
		}
		out[row.EmploymentID] = row
	}
	return out, nil
}

// activePays 批量读当下待遇版，缺版保持空值以便补缺。
func (q OpeningFactQuery) activePays(ctx context.Context, tx *ent.Tx, scope openingDays) (map[int64]*ent.HcmPerPay, error) {
	rows, err := tx.HcmPerPay.Query().Where(pay.TenantID(q.Tenant), pay.EmploymentIDIn(scope.ids...), pay.ReplacedByIsNil()).Order(ent.Asc(pay.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64]*ent.HcmPerPay{}
	for _, row := range rows {
		// 只采用该账套当日的有效版本。
		current, err := scope.current(row.OriginBookID, row.ValidFrom, row.ValidUntil)
		if err != nil {
			return nil, err
		}
		if !current {
			continue
		}
		// 同一工作存在两份当前待遇时不任选其一代入。
		if out[row.EmploymentID] != nil {
			return nil, roles.ErrConflict
		}
		out[row.EmploymentID] = row
	}
	return out, nil
}

// activePaySecrets 一次按金额编号取回全部现行工资密文，避免逐份查库。
func (q OpeningFactQuery) activePaySecrets(ctx context.Context, tx *ent.Tx, pays map[int64]*ent.HcmPerPay) (map[int64]*ent.HcmPerSecret, error) {
	ids := make([]int64, 0, len(pays))
	for _, row := range pays {
		// 每个现职只取自己的金额密文编号。
		if row != nil && row.AmountID > 0 {
			ids = append(ids, row.AmountID)
		}
	}
	out := map[int64]*ent.HcmPerSecret{}
	if len(ids) == 0 {
		return out, nil
	}
	// 按全部金额编号一次读取密文，再按主键建索引。
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(q.Tenant), s.IDIn(ids...), s.Item("SALARY")).Order(ent.Asc(s.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		// 金额密文与现职在内存一一对应。
		out[row.ID] = row
	}
	return out, nil
}

// activeWork 组合一份在职范围与当前待遇引用。
func (q OpeningFactQuery) activeWork(use ProfileUse, tables activeTables) (perstore.OpeningWork, error) {
	seg, row := tables.segs[use.Work], tables.pays[use.Work]
	if seg == nil || seg.OrgID <= 0 {
		return perstore.OpeningWork{}, roles.ErrConflict
	}
	// 缺失待遇时保持空引用以便名单补缺。
	var secret *ent.HcmPerSecret
	if row != nil {
		secret = tables.secrets[row.AmountID]
	}
	ref, err := q.workPayRef(row, secret)
	if err != nil {
		return perstore.OpeningWork{}, err
	}
	// 门店取当前主岗，工资引用按完整待遇计算。
	area := per.ActionArea{Book: use.Book, Company: use.Company, Store: strconv.FormatInt(seg.OrgID, 10)}
	return perstore.OpeningWork{Work: use.Work, Area: area, Pay: ref}, nil
}

// workPayRef 待遇缺失返回空值，存在时用已装载密文计算等值引用。
func (q OpeningFactQuery) workPayRef(row *ent.HcmPerPay, secret *ent.HcmPerSecret) (string, error) {
	if row == nil {
		return "", nil
	}
	if secret == nil || secret.Cipher == nil || secret.EraseState != "OPEN" || secret.PurgedAt != nil {
		return "", roles.ErrConflict
	}
	// 金额密文验读后计入待遇等值引用。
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
	owners, err := q.historyOwners(ctx, tx, companies)
	if err != nil || len(owners) == 0 {
		return nil, err
	}
	uses, err := q.staffUses(ctx, tx, owners)
	if err != nil {
		return nil, err
	}
	// 只把已核原号主和未替代工作主号段映射成号史。
	return staffWorks(owners, uses)
}

// historyOwners 按目标公司批量读原号主，不依赖当前可见范围。
func (q OpeningFactQuery) historyOwners(ctx context.Context, tx *ent.Tx, companies []string) ([]*ent.HcmPerStaffOwner, error) {
	return tx.HcmPerStaffOwner.Query().Where(o.TenantID(q.Tenant), o.CompanyKeyIn(companies...)).Order(ent.Asc(o.FieldID)).All(ctx)
}

// staffWorks 按原号主索引工作主号用途，缺号主引用即拒绝。
func staffWorks(owners []*ent.HcmPerStaffOwner, uses []*ent.HcmPerStaffUse) ([]perstore.StaffWork, error) {
	byID := map[int64]*ent.HcmPerStaffOwner{}
	for _, row := range owners {
		byID[row.ID] = row
	}
	out := make([]perstore.StaffWork, 0, len(uses))
	for _, row := range uses {
		// 每条工作主号用途都必须能回到本次已核号主。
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
	// 按号主与起始日排序，保持历史期间比较稳定。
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
		// 已生效事实按工作逐条纳入，原号补缺仍由号史规则核对。
		out = append(out, workMatter(q.Root, job))
	}
	entries, err := q.OpeningEntries(ctx, tx)
	return append(out, entries...), err
}

// OpeningEntries 提交与复核使用同一主体范围和同一阶段映射。
func (q OpeningFactQuery) OpeningEntries(ctx context.Context, tx *ent.Tx) ([]per.Matter, error) {
	subject := per.Matter{Tenant: q.Tenant, Subject: q.Root, Kind: "ROSTER", Period: orgfacts.Period{From: q.At.Format(time.DateOnly)}}
	return perstore.OpeningEntries(ctx, tx, subject)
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

// openingDocumentRef 只对确认属于入职居民身份证的现值换算模板比对标记，不改历史原件。
func (q OpeningFactQuery) openingDocumentRef(stored string, plain []byte) (string, error) {
	marker, err := q.Keys.DocumentMarker("CN_ID", plain)
	if err != nil {
		return "", roles.ErrConflict
	}
	// 护照、其他证件及原启用记录始终沿用各自的原标记。
	if stored != marker {
		return stored, nil
	}
	return q.Keys.DocumentMarker("ID", plain)
}
