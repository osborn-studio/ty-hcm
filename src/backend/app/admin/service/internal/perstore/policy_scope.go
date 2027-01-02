// 企业政策按原账套时区及组织有效日核对，不能接受文件自报的授权范围。
package perstore

import (
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	book "go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	link "go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	org "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/roles"
)

// policyArea 所有子类共用的固定范围与来源。
type policyArea struct {
	SchemaVersion int     `json:"schemaVersion"` // 核准结构版本
	Subtype       string  `json:"subtype"`       // 分类内的白名单子类
	Company       string  `json:"companyKey"`    // 实际业务公司
	Books         []int64 `json:"bookScope"`     // 办理和适用账套
	Units         []int64 `json:"orgScope"`      // 实际组织
	Zone          string  `json:"zone"`          // 统一业务日时区
	Business      string  `json:"business"`      // 人事业务
	Basis         string  `json:"basis"`         // 配置依据
}

// policySpec 只读固定字段，零值不能代替必填的子类内容。
type policySpec struct {
	policyArea                    // 适用范围
	policyNumbers                 // 编号内容
	lock          *lockPolicy     // 锁定账套及期间
	post          *postPolicy     // 双签岗位名册
	capacity      *capacityPolicy // 编制限额
	enable        *enablePolicy   // 雇主启用
	duty          *dutyPolicy     // 按雇主、门店、工资组双签的责任资料
	pay           *payPolicy      // 工资组合
	route         *routePolicy    // 固定审批规则
	sweep         *sweepPolicy    // 暂存清理作业的登记或停用
}

// policyNumbers 仅编号类允许发号参数。
type policyNumbers struct {
	Series   string `json:"seriesKey"`   // 实际发号域
	Prefix   string `json:"prefix"`      // 格式前缀
	Width    int    `json:"width"`       // 固定数字位数
	Start    int64  `json:"start"`       // 零代表沿用已核水位
	Evidence string `json:"maxEvidence"` // 核实历史最大号的依据
}

// parsePolicy 复用严格键名、拒绝重复字段和未知内容的来源解析。
func parsePolicy(kind string, raw []byte) (policySpec, error) {
	var spec policySpec
	if kind == "APPROVAL" {
		return parseApproval(raw)
	}
	if kind == "TEMPLATE" || kind == "MATCH" {
		return parseMaterial(kind, raw)
	}
	// 序列前缀按既有发号器的格式复核。
	if kind != "NUMBER" || decode(raw, &spec) != nil || !spec.validArea() || !keys(spec.Evidence, spec.Series) {
		return policySpec{}, roles.ErrInvalid
	}
	if spec.Subtype != "PERSON" && spec.Subtype != "STAFF" || spec.Start < 0 || spec.Width < 1 || spec.Width > maxNumberWidth || !uppercasePrefix(spec.Prefix) {
		return policySpec{}, roles.ErrInvalid
	}
	// 工号固定为字母加五位数字，提交时就拒绝，不留到核对。
	if spec.Subtype == "STAFF" && spec.Width != staffNumberWidth {
		return policySpec{}, roles.ErrInvalid
	}
	return spec, nil
}

// policyContext 供核准和发单在各自企业锁内重新查证同一份依赖。
type policyContext struct {
	ctx    context.Context // 当前企业身份
	tx     *ent.Client     // 锁内访问
	Tenant int64           // 企业号
	Book   int64           // 当前账套
}

// scope 账套和组织均按实际记录全数核实，禁止空集、重复编号或隐式借用其他企业的时区。
func (x policyContext) scope(a policyArea, day time.Time) error {
	if !slices.Contains(a.Books, x.Book) || len(a.Units) == 0 || a.Zone == "" || a.Zone == "Local" {
		return roles.ErrInvalid
	}
	zone, err := time.LoadLocation(a.Zone)
	if err != nil {
		return roles.ErrInvalid
	}
	if err = x.books(a); err != nil {
		return err
	}
	// 日期列用业务日，账套映射用该日的属地零时。
	at := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, zone)
	return x.units(a, day, at)
}

// books 校验文件声明的时区与各实际账套一致。
func (x policyContext) books(a policyArea) error {
	rows, err := x.tx.HcmBook.Query().Where(book.TenantID(x.Tenant), book.IDIn(a.Books...), book.Status("ENABLED"), book.TimeZone(a.Zone)).
		Order(ent.Asc(book.FieldID)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(a.Books) {
		return roles.ErrConflict
	}
	return nil
}

// units 一次取全部组织及其人事主账，按同一键对照，不用第一个匹配项。
func (x policyContext) units(a policyArea, day, at time.Time) error {
	rows, err := x.tx.HcmOrgVersion.Query().Where(org.TenantID(x.Tenant), org.OrgIDIn(a.Units...), org.Status("ON"),
		org.ValidFromLTE(day), org.Or(org.ValidUntilIsNil(), org.ValidUntilGT(day))).Order(ent.Asc(org.FieldID)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(a.Units) {
		return roles.ErrConflict
	}
	return x.primaryBooks(a, day, at)
}

// primaryBooks 每个组织在生效日只能归一个主账，而且要在范围内。映射登记在上级并包含下级时同样算数。
func (x policyContext) primaryBooks(a policyArea, day, at time.Time) error {
	tree, err := x.tree(day)
	if err != nil {
		return err
	}
	links, err := x.mainLinks(at)
	if err != nil {
		return err
	}
	// 归属不明、归两个账套或归范围外的账套都拒绝。
	for _, id := range a.Units {
		path, err := orgperiod.Path(tree, uint32(id))
		if err != nil {
			return roles.ErrConflict
		}
		owners := covering(links, path)
		if len(owners) != 1 || !slices.Contains(a.Books, owners[0]) {
			return roles.ErrConflict
		}
	}
	return nil
}

// tree 当日启用的组织及上下级。上级停用时路径会断开，不能再沿用它的映射。
func (x policyContext) tree(day time.Time) (map[uint32]orgperiod.Node, error) {
	rows, err := x.tx.HcmOrgVersion.Query().Where(org.TenantID(x.Tenant), org.Status("ON"), org.ValidFromLTE(day),
		org.Or(org.ValidUntilIsNil(), org.ValidUntilGT(day))).Order(ent.Asc(org.FieldID)).ForShare().All(x.ctx)
	if err != nil {
		return nil, err
	}
	tree := map[uint32]orgperiod.Node{}
	for _, r := range rows {
		tree[uint32(r.OrgID)] = orgactivation.Node(r)
	}
	return tree, nil
}

// mainLinks 取全企业启用账套的人事主账映射，才能发现同一门店被两个账套认领。
func (x policyContext) mainLinks(at time.Time) ([]*ent.HcmBookOrg, error) {
	ids, err := x.tx.HcmBook.Query().Where(book.TenantID(x.Tenant), book.Status("ENABLED")).IDs(x.ctx)
	if err != nil {
		return nil, err
	}
	return x.tx.HcmBookOrg.Query().Where(link.TenantID(x.Tenant), link.BookIDIn(ids...), link.Business("HR"), link.Purpose("PRIMARY"),
		link.ValidFromLTE(at), link.Or(link.ValidUntilIsNil(), link.ValidUntilGT(at))).Order(ent.Asc(link.FieldID)).ForShare().All(x.ctx)
}

// covering 列出覆盖这条组织路径的账套。映射在本组织，或者在上级而且写明包含下级。上级和本组织都登记到同一账套时只算一个。
func covering(links []*ent.HcmBookOrg, path []uint32) []int64 {
	var books []int64
	self := path[len(path)-1]
	for _, r := range links {
		id := uint32(r.OrgID)
		if slices.Contains(books, r.BookID) {
			continue
		}
		if id == self || r.IncludeChildren && slices.Contains(path, id) {
			books = append(books, r.BookID)
		}
	}
	return books
}
