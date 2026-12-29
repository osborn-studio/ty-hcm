// 工作详情由同一次重新核权的读取结果构造，不复用名册或上一家公司缓存。
package directory

import (
	"maps"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DetailScope 用稳定键区分同人不同公司及在同一公司的不同次工作。
type DetailScope struct {
	Employment int64  // 工作行号
	Company    uint32 // 公司
}

// DetailSource 对应经过原单读取权筛选的具体版本。
type DetailSource struct {
	Case     int64 // 原单
	Revision int64 // 原修订
}

// DetailTarget 详情和原单均绑定一次工作及观察日。
type DetailTarget struct {
	DetailScope              // 当前选择
	Day         string       // 查询日
	Source      DetailSource // 空为详情
}

// DetailRequest 由服务端填入当次身份，返回位置不参与确定可读字段。
type DetailRequest struct {
	Target    DetailTarget   // 选择的公司与工作
	Principal string         // 企业、账套、实名绑定
	Return    per.DailyQuery // 原名册筛选、快照与页签
}

// DetailEvent 仅保留当前获权的改动或交接，不将内部审核数据透出。
type DetailEvent struct {
	DetailScope              // 来源工作
	On          string       // 发生日
	Kind        string       // 业务类型
	Handler     string       // 获权经办人
	Source      DetailSource // 原单入口，未获权时为空
}

// DetailSnapshot 仅承载历史冻结的原单投影。
type DetailSnapshot struct {
	Target DetailTarget  // 原工作、日期和版本
	Work   per.DailyWork // 当时字段
}

// DetailSummary 0012 授权且已接通的摘要。未接通或无权时不提供行。
type DetailSummary struct {
	Target DetailTarget // 此次读取范围
	Kind   string       // 合同、假勤或绩效
	Text   string       // 当次展示文字
	Failed bool         // 当前读取失败，可以重试
	Source DetailSource // 获权穿透入口
}

// DetailPost 查询日实际在岗的一段主岗、兼岗或支援。
type DetailPost struct {
	SegmentID int64             // 仅用于服务端定位真实任职段
	Kind      string            // 段种类
	Fields    map[string]string // 获权岗位字段
}

// DetailRead 每次重验账套、绑定、0012 对象与逐叶权限及原单版本，先审计再交付原值。
type DetailRead func(DetailTarget) (DetailBasis, error)

// DetailBasis 一次读取只覆盖一个目标，历史字段与现值不得互相补齐。
type DetailBasis struct {
	Target    DetailTarget               // 实际核验的目标
	Principal string                     // 实际读取时的绑定
	Today     string                     // 公司业务日
	Current   bool                       // 工作现正在职
	Work      per.DailyWork              // 当前查询日的获权代表段，原单仅用于核对工作
	Original  *DetailSnapshot            // 原单冻结展示列
	Posts     []per.DailyWork            // 逐岗候选
	Summaries []DetailSummary            // 仅包含获权且已接通的模块
	Copies    []DetailCopy               // 详情或原修订的获权敏感项
	Events    []DetailEvent              // 当次有权的变动与交接
	Notes     []perstore.WorkNoteVersion // 有权读取的工作备注
}

// DetailView 只持有本次读取的展示项和返回位置。
type DetailView struct {
	files     map[int64]per.Original   // 只在服务器内用于本次已获权的原件下载
	links     map[DetailSource]bool    // 可点原单集合
	Posts     []DetailPost             // 当日全部获权岗位
	Summaries []DetailSummary          // 本次获权摘要或重试提示
	request   DetailRequest            // 再次穿透时重验的上下文
	Return    per.DailyQuery           // 返回原页
	Fields    map[string]string        // 页面基本信息
	Private   map[string]DetailValue   // 完整获权原值
	Events    []DetailEvent            // 查询日以前的记录
	Note      perstore.WorkNoteVersion // 查询日的有效版本
}

// Read 每次切公司或打开原单都要求新的读取，不把旧响应降级为默认内容。
func (q DetailRequest) Read(load DetailRead) (DetailView, error) {
	t := q.Target
	if err := q.validate(); err != nil || load == nil {
		return DetailView{}, roles.ErrInvalid
	}
	b, err := load(t)
	if err != nil {
		return DetailView{}, err
	}
	// 当前绑定或工作已改变时，不提示另一家是否存在。
	if b.Principal != q.Principal || b.Target != t || b.Work.CompanyID != t.Company || b.Work.Job == "" {
		return DetailView{}, roles.ErrNotFound
	}
	if _, err = per.BusinessPeriod(b.Today, ""); err != nil {
		return DetailView{}, roles.ErrConflict
	}
	return b.project(q)
}

// valid 有原单入口时必须带上正数修订。
func (s DetailSource) valid() bool {
	return s.Case > 0 && s.Revision > 0
}

// validate 只接受合法查询日和配对的原单版本。
func (q DetailRequest) validate() error {
	t := q.Target
	if t.Employment <= 0 || t.Company == 0 || q.Principal == "" || t.Day != q.Return.Day {
		return roles.ErrInvalid
	}
	if t.Source != (DetailSource{}) && !t.Source.valid() {
		return roles.ErrInvalid
	}
	_, err := q.Return.Collect(nil)
	return err
}

// project 取原单时不带出当前工作基本信息、备注和其他可点原单。
func (b DetailBasis) project(q DetailRequest) (DetailView, error) {
	q.Return.Filters = maps.Clone(q.Return.Filters)
	v := DetailView{request: q, Return: q.Return, links: map[DetailSource]bool{}}
	v.Return.Filters = maps.Clone(q.Return.Filters)
	if err := b.basic(&v); err != nil {
		return DetailView{}, err
	}
	// 基本项与受控明文必须一起成功。
	var err error
	v.Private, err = b.private()
	if err != nil {
		return DetailView{}, err
	}
	if err = v.collectFiles(b); err != nil {
		return DetailView{}, err
	}
	return v, nil
}

// basic 原单只从当时冻结并获权的原版取值，不从当前工作补齐。
func (b *DetailBasis) basic(v *DetailView) error {
	if b.Target.Source == (DetailSource{}) {
		return b.currentWork(v)
	}
	if x := b.Original; x != nil {
		if x.Target != b.Target || x.Work.CompanyID != b.Target.Company {
			return roles.ErrNotFound
		}
		v.Fields = x.Work.Display()
	}
	return nil
}

// currentWork 调用名册同一时点规则。已截止但未确认、未生效均不作为详情工作。
func (b *DetailBasis) currentWork(v *DetailView) error {
	q := per.DailyQuery{Day: b.Target.Day, Tab: "ALL"}
	list, err := q.Collect([]per.DailyWork{b.Work})
	if err != nil {
		return err
	}
	if len(list.Lines) != 1 || b.Work.Kind == "ENTRY" {
		return roles.ErrNotFound
	}
	// 已离职的工作即使今天查看也只允许使用历史副本。
	if len(list.Active) == 0 {
		b.Current, b.Posts = false, nil
	}
	v.Fields = list.Lines[0].Work.Display()
	v.Note, err = perstore.NoteAt(b.Notes, b.Target.Employment, b.Target.Day)
	if err != nil {
		return err
	}
	return b.history(v)
}

// history 不从跨公司记录或晚于观察日的事件产生原单入口。
func (b DetailBasis) history(v *DetailView) error {
	for _, row := range b.Events {
		if row.DetailScope != b.Target.DetailScope {
			continue
		}
		if _, err := per.BusinessPeriod(row.On, ""); err != nil || row.Source != (DetailSource{}) && !row.Source.valid() {
			return roles.ErrConflict
		}
		// 仅在事件自身可见时携带原单入口。
		if row.On <= b.Target.Day {
			v.Events = append(v.Events, row)
			v.links[row.Source] = true
		}
	}
	b.summaries(v)
	return b.posts(v)
}

// summaries 故障仅展示该摘要的重试状态，不能从缓存恢复旧正文或链接。
func (b DetailBasis) summaries(v *DetailView) {
	for _, row := range b.Summaries {
		if row.Target != b.Target {
			continue
		}
		// 限定已经接入的三类摘要。
		switch row.Kind {
		case "contract", "attendance", "performance":
			if row.Failed {
				row.Text, row.Source = "", DetailSource{}
			}
			v.Summaries = append(v.Summaries, row)
			v.links[row.Source] = true
		}
	}
}

// posts 仅本工作实际生效的获权岗位，按来源顺序展示。
func (b DetailBasis) posts(v *DetailView) error {
	q := per.DailyQuery{Day: b.Target.Day, Tab: "ACTIVE"}
	for _, row := range b.Posts {
		if row.CompanyID != b.Target.Company || row.Job != b.Work.Job || row.Root != b.Work.Root {
			continue
		}
		// 段日期直接复用名册判断。
		list, err := q.Collect([]per.DailyWork{row})
		if err != nil {
			return err
		}
		if len(list.Active) > 0 {
			v.Posts = append(v.Posts, DetailPost{SegmentID: row.ID, Kind: row.Kind, Fields: row.Display()})
		}
	}
	return nil
}

// Original 不根据猜测的单号尝试读取，不沿用详情核权结论。
func (v DetailView) Original(src DetailSource, load DetailRead) (DetailView, error) {
	if !src.valid() || !v.links[src] {
		return DetailView{}, roles.ErrNotFound
	}
	q := v.request
	q.Target.Source = src
	return q.Read(load)
}
