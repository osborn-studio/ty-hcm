// 以单个雇佣下批量核实的来源行计算工资预检，不修改任职段，不接触工资原文。
package directory

import (
	"cmp"
	"slices"

	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PayAxis 来自真实有效行和其独立核准的版本，不接受外部请求拼接。
type PayAxis struct {
	Unit, Currency string         // 由本段 PAY_GROUP 版本核准的单位和币种，缺失不可核兼岗
	Name           string         // 工作轴、批准类别、责任种类或获权范围
	Value          string         // 已核准的对象，PAY_BASIS 为待遇行号文本
	ID             int64          // 实际行号
	Revision       int64          // 原单修订
	Version        int64          // 版本
	Period         perroll.Window // 本行核准期间
	Digest         string         // 上游核验过的依据摘要
}

// PayTerms 按工资组合的核准版本比较，不根据名称拼接。
type PayTerms struct {
	Group    string // 工资组
	Payor    string // 发薪方
	Currency string // 币种
	Unit     string // 工资单位
}

// PayRate 只持有当前工作待遇版本和密文引用。
type PayRate struct {
	ID       int64          // pay 行号
	Revision int64          // 批准待遇修订
	AmountID int64          // 核准金额的受控引用
	Terms    PayTerms       // 本次待遇的核准组合
	Period   perroll.Window // 待遇期间
}

// PayPost 由原段、核准依据、历史账套和当前获权范围组成。
type PayPost struct {
	Job     int64          // 原段所属真实雇佣
	ID      int64          // 本段行号
	Number  string         // 段号文本
	Kind    string         // 主岗、支援或兼岗
	Parent  int64          // 派出段行号
	Share   string         // 份额键
	FTE     string         // 明示份额文本
	Terms   PayTerms       // 岗位对应核准工资组合
	Period  perroll.Window // 已按有效截止裁剪的实际段
	Books   []perroll.Book // 主核算及汇总责任
	Sources []PayAxis      // 通过类型、外键、成本及对象核验的依据和独立范围
}

// PayrollMonth 一次加载一个真实工作的完整月份，主核算账套须独立授权。
type PayrollMonth struct {
	Tenant     int64          // 企业
	Job        int64          // 雇佣主键
	Employment string         // 工作号文本
	Book       int64          // 本次核算账套
	Zone       string         // 公司账套时区
	Month      string         // 当地工资月
	Period     perroll.Window // 已裁有效截止的雇佣期间
	Axes       []PayAxis      // 主号、状态、用工关系、待遇轴
	Rates      []PayRate      // 未替代的待遇版本
	Posts      []PayPost      // 本工作所有实际段
}

// PaySlice 含可重算的机器依据，不向页面返回内部引用。
type PaySlice struct {
	segmentID     int64          // 签发复核物理段，已在行摘要内单独核入
	Parent        int64          // 当前支援唯一派出段
	ParentSources []PayAxis      // 原段获权和核准版本，只入引用摘要
	Share         string         // 受理份额
	Kind          string         // 已核任职类型
	Terms         PayTerms       // 本段核准组合
	Period        perroll.Window // 当月半开交集
	Segment       string         // 实际段号
	Staff         string         // 该工作当日工号
	PayID         int64          // 待遇原行
	FTE           string         // 标准十进制数量
	CountPay      bool           // 本片承担该工作一次工资
	CountFTE      bool           // 该份额是否单独统计
	BasisIDs      []int64        // 只含本段实际有效依据
	Sources       []PayAxis      // 本次采用的全部来源及版本
	Digest        string         // 冻结本片的依据摘要
}

// Preview 复用账套所在时区校验及自然月切片，任何缺口均不得形成可签发结果。
func (p PayrollMonth) Preview() ([]PaySlice, error) {
	month, err := perroll.Month(p.Month, p.Zone)
	if err != nil {
		return nil, err
	}
	if p.Tenant <= 0 || p.Book <= 0 || p.Job <= 0 || p.Employment == "" {
		return nil, roles.ErrConflict
	}
	// 先裁掉确定与本月无关的证据，仍在相关日期的异常照常阻断。
	p = p.forMonth(month)
	parents, err := p.postIndex()
	if err != nil {
		return nil, err
	}
	return p.collect(parents)
}

// collect 同一工作各段独立切分，支援不反向切断派出岗。
func (p PayrollMonth) collect(parents map[int64]PayPost) ([]PaySlice, error) {
	var out []PaySlice
	for _, post := range p.Posts {
		// 无权或缺版不发布其他已算出的片。
		parent := parents[post.Parent]
		if !post.matchesParent(parent) {
			return nil, roles.ErrConflict
		}
		rows, err := p.postSlices(post, parent)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	// 只有汇总责任时禁止作为主账签发，整月归其他主账则本账无行。
	if len(out) == 0 && p.groupBook() {
		return nil, perroll.ErrMissingBook
	}
	return out, nil
}

// postSlices 只改变工资预检行，原工作和派出段均保持不变。
func (p PayrollMonth) postSlices(post, parent PayPost) ([]PaySlice, error) {
	parts, err := perroll.Parts(p.Month, post.Period, p.boundaries(post, parent))
	if err != nil {
		return nil, err
	}
	var out []PaySlice
	for _, part := range parts {
		// 缺失或部分覆盖的主账仍是错误。正常交接只保留本账的片。
		row, owned, e := p.ownedSlice(post, parent, part)
		if e != nil {
			return nil, e
		}
		if owned {
			out = append(out, row)
		}
	}
	return out, nil
}

// coversPay 沿用旧预检半开期间语义。
func coversPay(span, part perroll.Window) bool {
	return payrollCovers(payrollPeriod(span), payrollPeriod(part))
}

// boundaries 汇集工作、待遇、组织、岗位、授权和主核算全部交界。
func (p PayrollMonth) boundaries(post, parent PayPost) []perroll.Window {
	bounds := []perroll.Window{p.Period}
	for _, r := range p.Rates {
		bounds = append(bounds, r.Period)
	}
	for _, a := range p.Axes {
		bounds = append(bounds, a.Period)
	}
	// 支援的交界取派出和接收范围的并集。
	if post.Parent > 0 {
		bounds = parent.bounds(bounds)
	}
	// 责任、成本和组织依据按本段取用。
	return post.bounds(bounds)
}

// bounds 接收来源只提供已按该段及获权范围校验后的原版。
func (post PayPost) bounds(out []perroll.Window) []perroll.Window {
	for _, b := range post.Books {
		out = append(out, b.Period)
	}
	for _, a := range post.Sources {
		out = append(out, a.Period)
	}
	return out
}

// activePay 取覆盖整片的来源并固定顺序，原切片和外部输入均不排序。
func activePay(rows []PayAxis, part perroll.Window) []PayAxis {
	var out []PayAxis
	for _, a := range rows {
		if coversPay(a.Period, part) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b PayAxis) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return out
}

// postIndex 按真实段行号定位父段，同额非支援期间不可重叠。
func (p PayrollMonth) postIndex() (map[int64]PayPost, error) {
	index := map[int64]PayPost{}
	shares := map[string][]perroll.Window{}
	for _, v := range p.Posts {
		if _, exists := index[v.ID]; exists || v.ID <= 0 || v.Job != p.Job {
			return nil, roles.ErrConflict
		}
		index[v.ID] = v
		// 派出段和支援可共用一份额，兼岗必须独立。
		if v.Kind != "SECONDMENT" {
			shares[v.Share] = append(shares[v.Share], v.Period)
		}
	}
	if !disjointShares(shares) {
		return nil, roles.ErrConflict
	}
	return index, p.checkPrimary()
}

// disjointShares 按起日排列本工作同一份额的每段，判断相交。
func disjointShares(shares map[string][]perroll.Window) bool {
	for _, spans := range shares {
		slices.SortFunc(spans, func(a, b perroll.Window) int { return cmp.Compare(a.From, b.From) })
		for i := 1; i < len(spans); i++ {
			if spans[i-1].Until == "" || spans[i-1].Until > spans[i].From {
				return false
			}
		}
	}
	return true
}

// primaryPeriods 只取主岗实际期间，支援日不反向分割主岗。
func (p PayrollMonth) primaryPeriods() []perroll.Window {
	var main []perroll.Window
	for _, v := range p.Posts {
		if v.Kind == "PRIMARY" {
			main = append(main, v.Period)
		}
	}
	return main
}

// checkPrimary 月内雇佣必须每天恰有一个正式主岗承担工作金额。
func (p PayrollMonth) checkPrimary() error {
	main := p.primaryPeriods()
	parts, err := perroll.Parts(p.Month, p.Period, main)
	if err != nil {
		return err
	}
	for _, part := range parts {
		// 切点内必须只有唯一主岗。
		count := 0
		for _, span := range main {
			if coversPay(span, part) {
				count++
			}
		}
		if count != 1 {
			return roles.ErrConflict
		}
	}
	return nil
}

// matchesParent 支援必须与派出段同一核准组合、同一份额、全期被覆盖。
func (post PayPost) matchesParent(parent PayPost) bool {
	switch post.Kind {
	case "PRIMARY", "PART_TIME":
		return post.Parent == 0
	case "SECONDMENT":
		return post.Parent > 0 && parent.ID == post.Parent && parent.Kind != "SECONDMENT" && post.Period.Until != "" &&
			coversPay(parent.Period, post.Period) && parent.Share == post.Share && parent.Terms == post.Terms &&
			payrollQuantity(post.FTE) == payrollQuantity(parent.FTE)
	}
	return false
}

// ownedSlice 在检查本账明细前先确定唯一主核算，不能因另一账套无查看权丢掉本账天数。
func (p PayrollMonth) ownedSlice(post, parent PayPost, part perroll.Window) (PaySlice, bool, error) {
	if !coversPay(p.Period, part) {
		return PaySlice{}, false, nil
	}
	book, err := perroll.Primary(part, post.Books)
	if err != nil || book != p.Book {
		return PaySlice{}, false, err
	}
	row, err := p.project(post, parent, part)
	return row, err == nil, err
}

// forMonth 在副本上排除历史及未来证据，不能让一月核算影响另一月复算。
func (p PayrollMonth) forMonth(month perroll.Window) PayrollMonth {
	axes := func(a PayAxis) perroll.Window { return a.Period }
	p.Axes = monthPayRows(p.Axes, month, axes)
	p.Rates = monthPayRows(p.Rates, month, func(r PayRate) perroll.Window { return r.Period })
	p.Posts = slices.Clone(p.Posts)
	// 每个主岗、兼岗与派出段分别核对来源。
	for i := range p.Posts {
		post := &p.Posts[i]
		post.Sources = monthPayRows(post.Sources, month, axes)
		post.Books = monthPayRows(post.Books, month, func(b perroll.Book) perroll.Window { return b.Period })
	}
	return p
}

// monthPayRows 只排除两个端点明确位于同一侧的来源，月首零长、倒置跨月及无法定位者仍交严格校验。
func monthPayRows[T any](rows []T, month perroll.Window, span func(T) perroll.Window) []T {
	out := make([]T, 0, len(rows))
	for _, row := range rows {
		w := span(row)
		if !w.Outside(month) {
			out = append(out, row)
		}
	}
	return out
}

// groupBook 汇总账套不能凭其他责任版取得该工作的主核算预检。
func (p PayrollMonth) groupBook() bool {
	for _, post := range p.Posts {
		for _, b := range post.Books {
			if b.ID == p.Book && b.GroupOnly {
				return true
			}
		}
	}
	return false
}
