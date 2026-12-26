// 单日名册仅处理已经过当前对象与字段投影的关系，不在规则层读取数据。
package per

import (
	"cmp"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/roles"
)

// DailyWork 是一份授权内的一段工作，真实入职日和本段生效日分别保留。
type DailyWork struct {
	History     []string          // 只含本工作获权且已核的历史工号
	LastDay     string            // 最后工作日，含当日
	Confirmed   bool              // 已确认结束
	Progress    string            // 最新入职单的办理进度
	Submitted   bool              // 已提交审批
	Valid       bool              // 当前修订仍有效
	Reentry     bool              // 已核实为重新入职
	ID          int64             // 仅用于内部稳定排序
	Root        string            // 归并后的自然人键
	Job         string            // 雇佣号
	Segment     string            // 段号
	CompanyID   uint32            // 稳定公司编号
	From, Until string            // 已裁剪的半开有效期间
	Entry       string            // 真实入职日
	Kind        string            // 主岗、兼岗或支援
	Fields      map[string]string // 0012 逐叶投影，缺键无权，已获权但无值传空串
}

// DailyQuery 按服务端业务日观察获权工作。
type DailyQuery struct {
	Search     string            // 完整姓名或工号
	OrderBy    string            // 白名单原文排序
	Descending bool              // 仅反转主排序
	Page, Size int               // 一基页码与页长
	Snapshot   string            // 续页凭据
	Tab        string            // 在职、已离职、待入职或全部
	Day        string            // 查询日
	Filters    map[string]string // 原文筛选字段
}

// DailyLine 一人一行，不将所属各工作作为前端字段。
type DailyLine struct {
	Support    []string  // 实际支援店名称，仅含当前有权的店
	Reentering bool      // 已离职且可见有效重入
	state      string    // 代表行所在页签
	Work       DailyWork // 当前代表工作
	Multiple   bool      // 筛选后仍有多家公司
}

// DailyList 只保存获权集合，统计先于分页。
type DailyList struct {
	Day    string               // 当前查询日
	Active map[string]DailyWork // 代表行选择前的在职段
	Lines  []DailyLine          // 按人去重的全量结果
	Jobs   int                  // 筛选命中的工作数
}

// dailyPerson 保存同一人仍可见的代表工作和标签。
type dailyPerson struct {
	line    DailyLine // 当前已选行
	company uint32    // 第一家在职公司
	reentry bool      // 可见待入职含重入
}

// dailyCollection 按实际段身份计量，代表行只用于显示。
type dailyCollection struct {
	people map[string]*dailyPerson // 可见人员
	jobs   map[string]string       // 工作与人员对应
	active map[string]DailyWork    // 在职任职段
}

// Collect 先选择符合当日及全部条件的工作，再按归并根计人。
func (q DailyQuery) Collect(rows []DailyWork) (DailyList, error) {
	if !q.valid() {
		return DailyList{}, roles.ErrInvalid
	}
	c := dailyCollection{map[string]*dailyPerson{}, map[string]string{}, map[string]DailyWork{}}
	// 组内选公司不受来源顺序影响。
	for _, w := range rows {
		if err := c.include(q, w); err != nil {
			return DailyList{}, err
		}
	}
	out := q.dailyLines(c.people, len(c.jobs))
	out.Active, out.Day = c.active, q.Day
	return out, nil
}

// include 同一工作不能归给两人，待入职单不增加雇佣数。
func (c dailyCollection) include(q DailyQuery, w DailyWork) error {
	if !w.valid() {
		return roles.ErrConflict
	}
	state := w.state(q.Day)
	if state == "" || !q.accepts(state) {
		return nil
	}
	// 先按裁剪前的键检查权限，再按页签去值；待入职缺值不等于无权。
	if !q.readable(w) {
		return roles.ErrForbidden
	}
	w = w.forTab(state)
	if !q.matches(w) {
		return nil
	}
	return c.add(w, state)
}

// forTab 只有获权状态才可改写，清除其他用途的历史编号与进度。
func (w DailyWork) forTab(state string) DailyWork {
	if state != "PENDING" {
		w.Progress = ""
	}
	if state == "ACTIVE" {
		return w
	}
	w.Fields = maps.Clone(w.Fields)
	// 待入职不允许显示或检索正式资料。
	status := "已离职"
	if state == "PENDING" {
		status = "待入职"
		w.History = nil
		w.dropEmploymentFields()
	}
	if _, ok := w.Fields["status"]; ok {
		w.Fields["status"] = status
	}
	return w
}

// employmentColumns 正式工作才可使用的列，在待入职上既不展示也不参与匹配。
var employmentColumns = []string{"staffNo", "department", "payGroup"}

// dropEmploymentFields 只保留获权键供导出复核，不把缺权的键补成空值。
func (w DailyWork) dropEmploymentFields() {
	for _, key := range employmentColumns {
		if _, ok := w.Fields[key]; ok {
			w.Fields[key] = ""
		}
	}
}

// pendingColumn 即使来源有旧工作原文，待入职也不能使用该列。
func (w DailyWork) pendingColumn(k string) bool {
	return w.Kind == "ENTRY" && slices.Contains(employmentColumns, k)
}

// add 只向同一人的候选集合追加当前可见行。
func (c dailyCollection) add(w DailyWork, state string) error {
	if !c.register(w, state) {
		return roles.ErrConflict
	}
	if c.people[w.Root] == nil {
		c.people[w.Root] = &dailyPerson{}
	}
	c.people[w.Root].add(w, state)
	return nil
}

// valid 无效的日期、类型和标识不能推定为在职。
func (w DailyWork) valid() bool {
	if w.ID <= 0 || w.Root == "" || w.CompanyID == 0 || !slices.Contains([]string{"PRIMARY", "SECONDMENT", "PART_TIME", "ENTRY"}, w.Kind) {
		return false
	}
	// 工作期间与在职终止日分别查验。
	if _, err := BusinessPeriod(w.Entry, w.LastDay); err != nil {
		return false
	}
	if _, err := parseDay(w.From); err != nil {
		return false
	}
	if w.Until != "" {
		if _, err := parseDay(w.Until); err != nil || w.From >= w.Until {
			return false
		}
	}
	return !w.Confirmed || w.LastDay != ""
}

// register 保留全部在职段，避免先选主岗掩盖支援份额矛盾。
func (c dailyCollection) register(w DailyWork, state string) bool {
	if state == "PENDING" {
		return true
	}
	if w.Job == "" || w.Segment == "" || c.jobs[w.Job] != "" && c.jobs[w.Job] != w.Root {
		return false
	}
	c.jobs[w.Job] = w.Root
	// 同一段只能有一个归属。
	if state == "ACTIVE" {
		if old, ok := c.active[w.Segment]; ok && (old.Job != w.Job || old.Kind != w.Kind) {
			return false
		}
		c.active[w.Segment] = w
	}
	return true
}

// valid 先校验允许的查询项，空结果也不能试探禁查字段。
func (q DailyQuery) valid() bool {
	if _, err := parseDay(q.Day); err != nil || q.Size < 0 || q.Size > 100 || q.Page < 0 {
		return false
	}
	if !slices.Contains([]string{"", "ACTIVE", "PENDING", "EXITED", "ALL"}, q.Tab) {
		return false
	}
	// 筛选与排序分别使用显示列中的允许子集。
	for k, v := range q.Filters {
		if v == "" || !slices.Contains([]string{"company", "store", "department", "position", "status"}, k) {
			return false
		}
	}
	return q.OrderBy == "" || slices.Contains(dailyColumns, q.OrderBy)
}

// dailyColumns 只允许名册页面字段，手机只在导出时单独申请。
var dailyColumns = []string{"name", "staffNo", "company", "department", "store", "position", "relation", "status", "date", "payGroup"}

// readable 消费 0012 已返回的逐叶结果，不从其他工作补齐字段。
func (q DailyQuery) readable(w DailyWork) bool {
	if _, ok := w.Fields[q.OrderBy]; q.OrderBy != "" && !ok {
		return false
	}
	for k := range q.Filters {
		if _, ok := w.Fields[k]; !ok {
			return false
		}
	}
	return true
}

// matches 仅处理已预先裁剪为获权明文的列。
func (q DailyQuery) matches(w DailyWork) bool {
	for k, v := range q.Filters {
		if w.Fields[k] != v {
			return false
		}
	}
	// 历史工号只能在该工作有当前工号权时查。
	number, ok := w.Fields["staffNo"]
	return q.Search == "" || w.Fields["name"] == q.Search || ok && (number == q.Search || slices.Contains(w.History, q.Search))
}

// Display 限定页面列，名称缺失与无权列严格区分。
func (w DailyWork) Display() map[string]string {
	fields := map[string]string{}
	for _, k := range dailyColumns {
		v, ok := w.Fields[k]
		if !ok || w.pendingColumn(k) {
			continue
		}
		// 名称为空不能回退到内部编号。
		if v == "" && slices.Contains([]string{"company", "department", "store", "position", "relation", "payGroup"}, k) {
			v = "名称未设置"
		}
		fields[k] = v
	}
	return fields
}

// ExportFields 待入职的已获权正式列在工作簿中留空。无权键始终缺失，交给逐行复核拒绝。
func (w DailyWork) ExportFields() map[string]string {
	fields := w.Display()
	if w.Kind == "ENTRY" {
		for _, k := range employmentColumns {
			if _, ok := w.Fields[k]; ok {
				fields[k] = ""
			}
		}
	}
	return fields
}

// state 当日工作按有效段截断，已离职只取覆盖最后工作日的那段。
func (w DailyWork) state(day string) string {
	if w.Kind == "ENTRY" {
		if w.Submitted && w.Valid && w.covers(day) && pendingProgress(w.Progress) {
			return "PENDING"
		}
		return ""
	}
	// 未确认的截止只在离职进度显示。
	if w.LastDay != "" && day > w.LastDay {
		if w.Confirmed && w.covers(w.LastDay) {
			return "EXITED"
		}
		return ""
	}
	if w.Entry <= day && w.covers(day) {
		return "ACTIVE"
	}
	return ""
}

// covers 从生效首日至首个失效日之前。
func (w DailyWork) covers(day string) bool {
	return w.From <= day && (w.Until == "" || day < w.Until)
}

// pendingProgress 只认仍需办理的送审阶段，不以非终态推断有效。
func pendingProgress(status string) bool {
	switch status {
	case "APPROVING", "PENDING_ARRIVAL", "APPROVAL_BLOCKED", "BLOCKED", "FAILED", "RESULT_UNKNOWN", "STAFF_CHECK", "RESCHEDULING", "RESCHEDULE_BLOCKED":
		return true
	}
	return false
}

// accepts 空页签只看在职。
func (q DailyQuery) accepts(state string) bool {
	return q.Tab == "ALL" || q.Tab == state || q.Tab == "" && state == "ACTIVE"
}

// add 只从命中的在职工作计算多公司标签。
func (p *dailyPerson) add(w DailyWork, state string) {
	if state == "ACTIVE" {
		if p.company == 0 {
			p.company = w.CompanyID
		}
		p.line.Multiple = p.line.Multiple || p.company != w.CompanyID
		if w.Kind == "SECONDMENT" && w.Fields["store"] != "" {
			p.line.Support = append(p.line.Support, w.Fields["store"])
		}
	}
	// 只有与离职结果同时命中的重入才能显示。
	p.reentry = p.reentry || state == "PENDING" && w.Reentry
	if p.line.prefer(w, state) {
		p.line.Work, p.line.state = w, state
	}
	p.line.Reentering = p.line.state == "EXITED" && p.reentry
}

// prefer 先比较页签，再选当天主岗或最近的已结束工作。
func (l DailyLine) prefer(w DailyWork, state string) bool {
	if l.state != state {
		return l.state == "" || state == "ACTIVE" || state == "EXITED" && l.state == "PENDING"
	}
	current := l.Work
	if state == "EXITED" && w.LastDay != current.LastDay {
		return w.LastDay > current.LastDay
	}
	// 跨公司先按入职日和数字编号选公司，避免其他公司的主岗改变结果。
	if order := cmp.Or(cmp.Compare(w.Entry, current.Entry), cmp.Compare(w.CompanyID, current.CompanyID)); order != 0 {
		return order < 0
	}
	if w.Kind != current.Kind && (w.Kind == "PRIMARY" || current.Kind == "PRIMARY") {
		return w.Kind == "PRIMARY"
	}
	return w.ID < current.ID
}

// dailyLines 同一人只输出选中的一行。
func (q DailyQuery) dailyLines(people map[string]*dailyPerson, jobs int) DailyList {
	out := DailyList{Jobs: jobs}
	for _, p := range people {
		slices.Sort(p.line.Support)
		p.line.Support = slices.Compact(p.line.Support)
		out.Lines = append(out.Lines, p.line)
	}
	// 不依赖字典迭代顺序。
	slices.SortFunc(out.Lines, q.compareLines)
	return out
}

// compareLines 同值取内部数字键，主排序降序也不翻转次键。
func (q DailyQuery) compareLines(a, b DailyLine) int {
	// 不适用的列无论升降序都排在有值工作之后，同组仍由稳定键打破同值。
	if left, right := a.Work.pendingColumn(q.OrderBy), b.Work.pendingColumn(q.OrderBy); left != right {
		if left {
			return 1
		}
		return -1
	}
	order := cmp.Compare(a.Work.Fields[q.OrderBy], b.Work.Fields[q.OrderBy])
	if q.Descending {
		order = -order
	}
	return cmp.Or(order, cmp.Compare(a.Work.ID, b.Work.ID), cmp.Compare(a.Work.Root, b.Work.Root))
}
