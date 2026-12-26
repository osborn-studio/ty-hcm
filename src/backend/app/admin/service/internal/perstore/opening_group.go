// 名单从已选的真实业务组取得输入。只产出整组落岗计划，不能替代事务核准和写入。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// OpeningBasis 由上游在送核和采用时按同一口径生成，缺一行或换版均失效。
type OpeningBasis struct {
	Group   int64  // 原业务组号
	Attempt string // 原组同一次尝试
	Digest  string // 整组原件及行内容摘要
	Facts   string // 依赖、本人、卡、现职、范围和核准依据的冻结版
	Maker   string // 提交来源
	Checker string // 核对来源
	Count   int    // 原件绑定的总行数
}

// OpeningProfile 通过权限层给出的等值引用来核一致性，不携带原文。
type OpeningProfile struct {
	Name     string // 姓名
	Phone    string // 电话
	Document string // 证件类型与号码
	Card     string // 银行、卡号与归属
}

// OpeningRow 对应 0058 已核定的一条业务行。公司原号按文本保留。
type OpeningRow struct {
	Origin   string         // 公司原号来源键
	Person   string         // 核准主体根
	Area     per.ActionArea // 业务范围
	Number   string         // 原号
	Profile  OpeningProfile // 共用值引用
	Pay      string         // 该公司核准工资依据引用
	HiredOn  string         // 真实入职日
	TrialEnd string         // 原试用截止
	Enabled  string         // 配置双核的公司启用日
	Job      per.SeatNeed   // 经核实的主岗编制输入
}

// OpeningGroup 仅使用同一企业锁内的完整事实，按人逐组独立决定。
type OpeningGroup struct {
	Matters  []per.Matter    // 同一锁内的在办、历史工作及实际结果
	Profile  OpeningProfile  // 已有共用值
	Active   []OpeningWork   // 完整在职范围
	History  []StaffWork     // 原工作主号与人员归属
	Frozen   OpeningBasis    // 本次核对凭据
	Current  OpeningBasis    // 当前组及依赖
	Review   OpeningReview   // 经办与核对的授权来源
	Names    OpeningNames    // 候选逐人重核结果
	Rows     []OpeningRow    // 全组已核原行
	Day      string          // 当前业务日
	Complete bool            // 身份、共用资料、历史和经营依据均已查清
	Limits   []per.SeatLimit // 核准编制
	Seats    []per.SeatPart  // 实际占用和预留
}

// OpeningPlan 仅供事务内采用，不含开户、发号、查验或入职审批指令。
type OpeningPlan struct {
	Pay    map[int64]string // 只给缺工资的原工作补值
	Add    OpeningProfile   // 只许新增的共用值
	Create []OpeningRow     // 新雇佣及主岗
	Occupy []per.SeatPart   // 新实占
}

// Plan 先重验整组，再逐项构造，任何拒绝都只返回空计划。
func (g OpeningGroup) Plan() (OpeningPlan, error) {
	p, _, err := g.prepare()
	if err != nil {
		return OpeningPlan{}, err
	}
	if err = g.Review.CheckNames(g.Names); err != nil {
		return OpeningPlan{}, err
	}
	return p, nil
}

// prepare 待核和采用共用整组检查，只有正式采用时才交写入差额。
func (g OpeningGroup) prepare() (OpeningPlan, []per.Matter, error) {
	if err := g.valid(); err != nil {
		return OpeningPlan{}, nil, err
	}
	work, err := g.indexWorks()
	if err != nil {
		return OpeningPlan{}, nil, err
	}
	guards, err := g.guards(work)
	if err != nil {
		return OpeningPlan{}, nil, err
	}
	// 闭合整组资料及席位后才允许取得在办。
	p, err := g.lines(work)
	if err != nil {
		return OpeningPlan{}, nil, err
	}
	return p, guards, nil
}

// lines 已验证唯一工作后才生成组内差额。
func (g OpeningGroup) lines(work map[string]OpeningWork) (OpeningPlan, error) {
	p := OpeningPlan{Pay: map[int64]string{}}
	for _, row := range g.Rows {
		if err := p.applyRow(g, row, work[row.Area.Company]); err != nil {
			return OpeningPlan{}, err
		}
	}
	return p.finish(g)
}

// finish 实占不足时不输出其他公司或其他行的任何计划。
func (p OpeningPlan) finish(g OpeningGroup) (OpeningPlan, error) {
	if err := p.occupy(g); err != nil {
		return OpeningPlan{}, err
	}
	p.Add = g.Profile.additional(g.Rows[0].Profile)
	return p, nil
}

// valid 不依赖文件内行号或当前查看范围确认同一组。
func (g OpeningGroup) valid() error {
	b := g.Current
	// 核对人尚在待办时单独重验，其他依据不同时不得换人继续。
	frozen := g.Frozen
	frozen.Checker = b.Checker
	if !g.Complete || b != frozen || b.Group < 1 || b.Attempt == "" || b.Digest == "" || b.Facts == "" || b.Count != len(g.Rows) || b.Count == 0 {
		return orgfacts.ErrConflict
	}
	if b.Maker != g.Review.Maker.Basis {
		return orgfacts.ErrForbidden
	}
	if _, err := per.BusinessPeriod(g.Day, ""); err != nil {
		return err
	}
	return g.qualify()
}

// qualify 当前资格、经营范围与身份核实都不能从表格读取。
func (g OpeningGroup) qualify() error {
	b := g.Current
	if err := g.authorize(); err != nil {
		return err
	}
	if b.Checker != g.Review.Checker.Basis || b.Checker != g.Frozen.Checker {
		return errOpeningChecker
	}
	return nil
}

// authorize 每家公司只许一行，来源缺失、重复或跨人都拒绝。
func (g OpeningGroup) authorize() error {
	areas := make([]per.ActionArea, 0, len(g.Rows))
	companies, origins := map[string]bool{}, map[string]bool{}
	for _, row := range g.Rows {
		if row.Person != g.Review.Person || row.Origin == "" || origins[row.Origin] || companies[row.Area.Company] {
			return orgfacts.ErrConflict
		}
		origins[row.Origin], companies[row.Area.Company] = true, true
		areas = append(areas, row.Area)
	}
	// 既有工作即便不在文件内仍纳入共用资料的授权范围。
	for _, w := range g.Active {
		areas = append(areas, w.Area)
	}
	return g.Review.Authorize(areas)
}

// create 岗位起点只取已核准启用日，工资与历史试用日期由各公司独立保留。
func (p *OpeningPlan) create(r OpeningRow) error {
	if !staffKey(r.Number) || r.Pay == "" || !r.Profile.valid() {
		return orgfacts.ErrConflict
	}
	period, err := per.BusinessPeriod(r.Enabled, "")
	if err != nil || r.HiredOn > r.Enabled {
		return orgfacts.ErrInvalid
	}
	// 不从真实入职起点构造任职或编制，允许试用早于启用完成。
	if _, err = per.BusinessPeriod(r.HiredOn, r.TrialEnd); err != nil {
		return err
	}
	r.Job.Kind, r.Job.Period, r.Job.Scope = "PRIMARY", period, orgfacts.Period{}
	// 只有整组的补缺指令可以写共用项。
	r.Profile = OpeningProfile{}
	p.Create = append(p.Create, r)
	return nil
}

// valid 新增行要求已核清完整的共用值。
func (p OpeningProfile) valid() bool {
	return p.Name != "" && p.Phone != "" && p.Document != "" && p.Card != ""
}

// occupy 启用只增加新主岗实占，不退既有编制或复用其他申请席位。
func (p *OpeningPlan) occupy(g OpeningGroup) error {
	if len(p.Create) == 0 {
		return nil
	}
	jobs := make([]per.SeatNeed, 0, len(p.Create))
	for _, v := range p.Create {
		jobs = append(jobs, v.Job)
	}
	// 不能把名单当作已有席位的改期。
	delta, err := per.PlanSeats(jobs, g.Limits, g.Seats)
	if err != nil {
		return err
	}
	if len(delta.Keep)+len(delta.Release) != 0 {
		return orgfacts.ErrConflict
	}
	p.Occupy = delta.Add
	return nil
}
