// 新版预检和确认只提供选组计划。逐组写入仍由发单和待核名单事务负责。
package directory

import (
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ImportIndex 同一读视图的整批核实依据，不能由上传者填写。
type ImportIndex struct {
	Tenant  int64                          // 原企业
	Receive int64                          // 原接收账套，只参与真实业务组的选取
	Reviews map[int]ImportReview           // 0012 授权及依赖核实
	Facts   map[int]perfile.ImportIdentity // 0023 登记或启用人员、公司原号及业务账套
	History map[string]perselect.PriorLine // 按原业务键定位的前件或查明无前件
}

// ImportChoice 只在服务端保留提交单元；不含上传原文。
type ImportChoice struct {
	Key      string               // 稳定组键
	State    string               // 可选、回读或需先处理的状态
	Changed  bool                 // 原组已受理后改内容
	Original string               // 已有尝试只回读
	Unit     perstore.ImportGroup // 只有合格和已选组才有办理行
}

// ImportPlan 绑定原件、模板、规则、身份范围及逐组核对依据。
type ImportPlan struct {
	Basis    ImportPreflight         // 首次接收依据
	Tenant   int64                   // 企业
	Receive  int64                   // 上传账套
	Groups   []ImportChoice          // 稳定次序
	Snapshot string                  // 选择提交时重新比对
	problems []ImportProblem         // 仅供原经办当次查看
	report   []byte                  // 仅本次预检的问题位置和固定改法，不入组摘要
	resume   map[string]ImportChoice // 未改内容的新人回读凭据及真实行，不向页面发布
	progress string                  // 当前在内存中的选择及前件完整性
}

// Report 交出独立副本，防止下载方改写同一预检依据。
func (p ImportPlan) Report() []byte { return slices.Clone(p.report) }

// ImportSelection 空键清单表示默认整批。
type ImportSelection struct {
	Snapshot string   // 原预检依据
	Keys     []string // 明选的独立组
}

// ImportRecheck 由 0012 及业务层核对原组、当前授权及前件，行号指本次已验签原件。
type ImportRecheck func(ImportPreflight, []perstore.ImportGroup) (map[int]bool, error)

// Plan 沿用原预检，不能从外部接收改写后的已验证行。
func (p ImportPreflight) Plan(raw []byte, now time.Time, inspect func([]perfile.Row) (ImportIndex, error)) (ImportPlan, error) {
	if inspect == nil {
		return ImportPlan{}, roles.ErrForbidden
	}
	// 查证全部原业务键后，复用 0057 的逐行报告判断。
	var index ImportIndex
	checked, err := p.Parse(raw, now, func(rows []perfile.Row) (map[int]ImportReview, error) {
		var e error
		index, e = inspect(rows)
		return index.Reviews, e
	})
	if err != nil {
		return ImportPlan{}, err
	}
	return index.plan(p, checked)
}

// plan 先从核实的登记或本人取得独立组，再按组决定查原单还是可选。
func (x ImportIndex) plan(p ImportPreflight, checked CheckedImport) (ImportPlan, error) {
	groups, err := p.Layout.Bind(x.Tenant, checked.Rows, x.Facts)
	if err != nil || x.Receive < 1 {
		return ImportPlan{}, roles.ErrConflict
	}
	plan := ImportPlan{Basis: p, Tenant: x.Tenant, Receive: x.Receive, report: checked.Report}
	for _, g := range groups {
		v := x.choice(g, p.Layout)
		plan.Groups = append(plan.Groups, v)
		if p.Layout == perfile.HireLayout && !v.Changed && (v.State == "SELECTED" || v.State == "ACCEPTED" || v.State == "APPLIED") {
			plan.remember(v, x.unit(g, perselect.Disposition{}, p.Layout))
		}
	}
	// 同登记改变内容须先比较原组摘要，不能提前标为坏行而丢失回查关系。
	if p.Layout == perfile.HireLayout {
		if err = plan.changedReport(checked.Rows, x.Facts); err != nil {
			return ImportPlan{}, err
		}
	}

	plan.progress = orgDigest(plan.Groups)
	plan.Snapshot = plan.seal()
	return plan, nil
}

// changedReport 只为原组确有变化的登记追加回查指引，以物理行序出具。
func (p *ImportPlan) changedReport(rows []perfile.Row, facts map[int]perfile.ImportIdentity) error {
	changed := map[string]bool{}
	for _, g := range p.Groups {
		if g.Changed {
			changed[g.Key] = true
		}
	}
	defer func() { p.captureProblems(rows) }()
	if len(changed) == 0 {
		return nil
	}
	// 按登记键定位变动行，工作簿换序不会改变查原单的指引。
	for i, r := range rows {
		if changed[facts[r.Line].Origin(p.Tenant)] {
			rows[i].Issues = append(r.Issues, perfile.Issue{Column: 1, Code: "ORIGINAL"})
		}
	}
	var err error
	p.report, err = p.Basis.Layout.Report(rows)
	return err
}

// seal 确认时在服务端按同样结构重算，页面只提交摘要和组键。
func (p ImportPlan) seal() string {
	return orgDigest("PER_IMPORT_SELECTION", p.Basis, p.Tenant, p.Receive, p.snapshotGroups())
}

// choice 有问题行阻断本组；查不到前件结论时保留待核，不自动当成新组。
func (x ImportIndex) choice(g perfile.Group, l perfile.ImportLayout) ImportChoice {
	v := ImportChoice{Key: g.Key, State: "FAILED"}
	if g.Issue != "" {
		return v
	}
	prior, err := x.prior(g)
	if err != nil {
		v.State = "PENDING"
		return v
	}
	// 已收、已选或采用只查原件，绝不下发可办理行。
	v.State, v.Changed, v.Original = prior.State, prior.Changed, prior.Attempt
	if v.State == "ELIGIBLE" {
		v.Unit = x.unit(g, prior, l)
	}
	return v
}

// prior 只以本次核实的业务键定位前件。
func (x ImportIndex) prior(g perfile.Group) (perselect.Disposition, error) {
	keys := make([]string, len(g.Rows))
	for i, r := range g.Rows {
		keys[i] = x.Facts[r.Line].Origin(x.Tenant)
	}
	return perselect.Prior(g.Key, g.Digest, keys, x.History)
}

// unit 有接收账套的实际行则优先，否则以最小真实业务账套作为受理组。
func (x ImportIndex) unit(g perfile.Group, prior perselect.Disposition, l perfile.ImportLayout) perstore.ImportGroup {
	u := perstore.ImportGroup{Tenant: x.Tenant, Key: g.Key, Digest: g.Digest, Prior: prior.Attempt, Hire: l == perfile.HireLayout}
	for _, r := range g.Rows {
		fact := x.Facts[r.Line]
		key := fact.Origin(x.Tenant)
		u.Lines = append(u.Lines, perstore.ImportRoute{Row: r.Line, Book: fact.Book, Origin: key, Prior: prior.Previous[key]})
		// 其他业务账套逐行保留，不制造接收账套修订。
		if u.Book == 0 || fact.Book == x.Receive || u.Book != x.Receive && fact.Book < u.Book {
			u.Book = fact.Book
		}
	}
	return u
}

// Select 先按预检原貌选择，再在提交前整批重核，一行失权整组不写。
func (p ImportPlan) Select(now time.Time, req ImportSelection, check ImportRecheck) ([]ImportChoice, error) {
	if check == nil || p.Snapshot == "" || req.Snapshot != p.Snapshot || p.progress != orgDigest(p.Groups) || p.Snapshot != p.seal() {
		return nil, roles.ErrConflict
	}
	if p.Basis.First.IsZero() || now.Before(p.Basis.First) || !now.Before(p.Basis.First.Add(24*time.Hour)) {
		return nil, roles.ErrConflict
	}
	units, err := p.choose(req.Keys)
	if err != nil {
		return nil, err
	}
	// 独立副本交核对接点，避免在核对中替换已选单元。
	ok, err := check(p.Basis, cloneUnits(units))
	if err != nil {
		return nil, err
	}
	return p.restore(reviewedGroups(units, ok)), nil
}

// cloneUnits 连同行切片一起复制，不暴露可变引用。
func cloneUnits(units []perstore.ImportGroup) []perstore.ImportGroup {
	out := slices.Clone(units)
	for i := range out {
		out[i].Lines = slices.Clone(out[i].Lines)
	}
	return out
}

// choose 复用旧入口的整批及明选规则，输出独立副本。
func (p ImportPlan) choose(keys []string) ([]perstore.ImportGroup, error) {
	choices := make([]perselect.Choice, len(p.Groups))
	byKey := map[string]perstore.ImportGroup{}
	for i, v := range p.intent() {
		choices[i] = perselect.Choice{Key: v.Key, State: v.State}
		byKey[v.Key] = v.Unit
	}
	selected, err := perselect.Choose(choices, keys)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	// 一次按组取得全部行，确认接点不会拿到未选组。
	out := make([]perstore.ImportGroup, len(selected))
	for i, k := range selected {
		out[i] = byKey[k]
		out[i].Lines = slices.Clone(out[i].Lines)
	}
	return out, nil
}

// reviewedGroups 未给出当前结论的行也视为未通过，其他组可以独立继续。
func reviewedGroups(units []perstore.ImportGroup, valid map[int]bool) []ImportChoice {
	out := make([]ImportChoice, len(units))
	for i, u := range units {
		out[i] = ImportChoice{Key: u.Key, State: "SELECTED", Unit: u}
		for _, line := range u.Lines {
			if !valid[line.Row] {
				out[i] = ImportChoice{Key: u.Key, State: "FAILED"}
				break
			}
		}
	}
	return out
}
