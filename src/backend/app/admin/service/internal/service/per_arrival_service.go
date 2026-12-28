// 现场亲验判定只消费企业锁内的当前事实。确认、改期和正式执行分步办理。
package service

import (
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
)

// ArrivalScope 在企业、账套、公司和门店范围内核对每次动作。
type ArrivalScope struct {
	Tenant  int64  // 企业
	Book    int64  // 原办理账套
	Company string // 真实雇主
	Store   int64  // 实际门店
}

// ArrivalKey 只认当前原批准及生效指令，连续改期后旧代不可用。
type ArrivalKey struct {
	Scope      ArrivalScope // 业务范围
	Case       int64        // 原单
	Revision   int64        // 原批准修订
	Execution  int64        // 原执行
	Generation int64        // 当前指令代
	Day        string       // 已落实的有效日期
}

// ArrivalGrant 上游复核完整资格和实际身份，办理权和到岗权分开读取。
type ArrivalGrant struct {
	Scope ArrivalScope // 授权范围
	Actor ReviewActor  // 实际身份及各项独立资格
	Role  string       // 本店 HR 或门店人员
}

// ArrivalFact 到店记录独立于原计划、操作时刻和查验结论。
type ArrivalFact struct {
	ID         int64     // 报到事实
	Edition    int64     // 事实版本
	State      string    // 已到、仅有消息、待核或确实未到
	Episode    string    // 同一次报到凭证
	Source     int64     // 门店核实依据
	Actual     string    // 真实日期
	ReportedAt time.Time // 补报时刻
}

// ArrivalInspection 实际查验人亲自签署的本次记录。
type ArrivalInspection struct {
	ID       int64       // 亲验记录
	Key      ArrivalKey  // 查验时的原批准和有效指令
	Fact     int64       // 本次报到事实
	Edition  int64       // 报到版次
	Actual   string      // 亲验核准日期
	By       ReviewStamp // 原实际查验人
	At       time.Time   // 实际查验时刻
	Person   bool        // 已见本人
	Original bool        // 已对照证件原件
	Match    bool        // 确认对得上
	Current  bool        // 尚未作废且未用于其他尝试
}

// ArrivalRequest 请求只能指向本单服务端已保存的亲验记录。
type ArrivalRequest struct {
	Key        ArrivalKey // 目标指令
	Expected   int64      // 页面版本
	Inspection int64      // 本次查验
	Actual     string     // 员工实际到岗日
}

// ArrivalConfirmation 从持久确认记录加载，不能从本次请求推补。
type ArrivalConfirmation struct {
	ID      int64          // 原确认凭据
	Request ArrivalRequest // 原始确认内容
	By      ReviewStamp    // 实际签署人
	Fact    int64          // 受核报到
	Edition int64          // 报到版本
}

// ArrivalCase 由命令端锁内装配，判定结果不能单独授权写正式任职。
type ArrivalCase struct {
	NumberExhausted bool                 // 工号侧已核准最大号 99999 且无本人旧号
	NumberWaiting   bool                 // 等待核号或余额，核出本人原号后两项均为否
	Key             ArrivalKey           // 已落实指令
	Version         int64                // 受理版本
	Zone            string               // 核准的当地业务时区
	Now             time.Time            // 服务器时刻
	Subject         string               // 本人自然人
	Aliases         map[string]string    // 已核准归属
	Approved        bool                 // 已批准且原批准依据经当前复核
	Execution       string               // 原执行状态
	Change          string               // 关联改期进度
	Review          EntryVerification    // 当前本人认可、核卡及查重结论
	Fact            ArrivalFact          // 已保存的实际报到或消息
	Inspection      ArrivalInspection    // 本次亲验依据
	Saved           *ArrivalConfirmation // 原确认回执
}

// valid 当前指令须具备完整业务归属和严格日期。
func (k ArrivalKey) valid() bool {
	return k.original() && k.Execution > 0 && k.Generation > 0
}

// original 送审前取消的原稿也有业务归属和修订。
func (k ArrivalKey) original() bool {
	s := k.Scope
	company, err := per.BusinessKey(s.Company)
	if err != nil || company != s.Company || s.Tenant <= 0 || s.Book <= 0 || s.Store <= 0 {
		return false
	}
	_, err = per.BusinessPeriod(k.Day, "")
	return err == nil && k.Case > 0 && k.Revision > 0
}

// permits 范围及本人回避按原键、代理双方和核准别名检查。
func (v ArrivalCase) permits(a ArrivalGrant) bool {
	return v.Key.valid() && v.inScope(a)
}

// inScope 身份回避同样适用于尚无执行记录的取消稿。
func (v ArrivalCase) inScope(a ArrivalGrant) bool {
	if a.Scope != v.Key.Scope || a.Role != "HR" && a.Role != "STORE" || !a.Actor.Stamp().valid() {
		return false
	}
	g := per.ProfileGrant{Actor: a.Actor.Actor, Principal: a.Actor.Principal}
	return v.Key.original() && v.Version > 0 && g.Independent(v.Aliases, []string{v.Subject})
}

// CanInspect 只有待到岗的一人可按本店到岗权查看本单查验材料。
func (v ArrivalCase) CanInspect(a ArrivalGrant) bool {
	return v.permits(a) && a.Actor.Arrival && a.Actor.Original && v.Approved && v.Saved == nil && v.Execution == "READY" &&
		v.Review.Stage == "ARRIVAL" && v.Change == "NONE"
}

// Confirm 同日才确认，提前或推迟均留下真实报到和亲验，交改期另审。
func (v ArrivalCase) Confirm(a ArrivalGrant, q ArrivalRequest) string {
	if !v.permits(a) || !a.Actor.Arrival || q.Key != v.Key {
		return "DENY"
	}
	// 先核权再查已有回执，原指令未明时只回查。
	if v.unresolved() {
		return "QUERY"
	}
	if v.Saved != nil {
		if v.recorded(a, q) {
			return "REPLAY"
		}
		return "DENY"
	}
	return v.firstConfirmation(a, q)
}

// firstConfirmation 无保存的亲验或有争议时不能自动办理。
func (v ArrivalCase) firstConfirmation(a ArrivalGrant, q ArrivalRequest) string {
	if !v.CanInspect(a) || q.Expected != v.Version || !v.examined(a, q) || !v.Review.MayArrive(a.Actor) {
		return "DENY"
	}
	if q.Actual != v.Key.Day {
		return v.numberStep("CHANGE_DATE")
	}
	return v.numberStep("CONFIRM")
}

// numberStep 工号端按原号、最大号及在途记录核定，只拦继续办理，不阻止独立报到和亲验。
func (v ArrivalCase) numberStep(next string) string {
	if v.NumberExhausted {
		return "BLOCKED"
	}
	if v.NumberWaiting {
		return "WAIT"
	}
	return next
}

// recorded 连点只读同一人、同一事实版本和同一内容已确认的结果。
func (v ArrivalCase) recorded(a ArrivalGrant, q ArrivalRequest) bool {
	r := v.Saved
	return r != nil && r.ID > 0 && r.By == a.Actor.Stamp() && r.Request == q && q.Expected > 0 && q.Inspection > 0 && q.Actual == v.Key.Day &&
		r.Fact > 0 && r.Fact == v.Fact.ID && r.Edition > 0 && r.Edition == v.Fact.Edition && v.Fact.Actual == q.Actual
}

// examined 不能把计划提出人、旧亲验或口头消息当作实际到岗。
func (v ArrivalCase) examined(a ArrivalGrant, q ArrivalRequest) bool {
	p := v.Inspection
	if p.ID <= 0 || p.ID != q.Inspection || p.Key != v.Key || p.By != a.Actor.Stamp() || !p.Current {
		return false
	}
	f := v.Fact
	if !f.present(v.Now, v.Zone) || p.Fact != f.ID || p.Edition != f.Edition || p.Actual != f.Actual || q.Actual != p.Actual {
		return false
	}
	// 本人和证件实物分别核实，查验时间不能早于真实到岗日。
	return p.Person && p.Original && p.Match && v.Review.DuplicateClear && arrivalTime(f.Actual, p.At, v.Now, v.Zone)
}

// present 只有核准的实际报到可以进入查验，不用登记时刻替换实际日期。
func (f ArrivalFact) present(now time.Time, zone string) bool {
	episode, err := per.BusinessKey(f.Episode)
	return err == nil && episode == f.Episode && f.State == "REPORT" && f.ID > 0 && f.Edition > 0 && f.Source > 0 && arrivalTime(f.Actual, f.ReportedAt, now, zone)
}

// arrivalTime 使用已核准的当地日期，禁止设备默认时区和未来报到。
func arrivalTime(day string, at, now time.Time, zone string) bool {
	if at.IsZero() || now.IsZero() || at.After(now) || zone == "" || zone == "Local" {
		return false
	}
	period, err := per.BusinessPeriod(day, day)
	if err != nil {
		return false
	}
	start, _, err := per.PeriodBounds(period, zone)
	return err == nil && !at.Before(start)
}

// Resume 唯有已恢复为可执行并保有原确认者资格的当前指令能继续，照片无需重新开放。
func (v ArrivalCase) Resume(original ArrivalGrant) string {
	if v.unresolved() {
		return "QUERY"
	}
	if v.Execution == "APPLIED" {
		return "REPLAY"
	}
	if v.Execution != "READY" || !v.canResume(original) {
		return "WAIT"
	}
	// 查验人与经办即便是同一人，也不能凭经办权代替原到岗资格。
	q := v.Saved.Request
	if q.Key != v.Key || !v.recorded(original, q) || !v.examined(original, q) || !v.Review.arrivalAccepted() {
		return "WAIT"
	}
	return v.numberStep("RESUME")
}

// canResume 受阻恢复仍要核待到岗或办理中，不能用单独的可执行状态绕过终态。
func (v ArrivalCase) canResume(a ArrivalGrant) bool {
	switch v.Review.Stage {
	case "ARRIVAL", "BLOCKED", "PROCESSING":
		return v.Approved && v.Saved != nil && v.Change == "NONE" && v.permits(a) && a.Actor.Arrival
	default:
		return false
	}
}

// arrivalSource 兼容旧数字来源与服务端受控引用，受控引用以原事实编号作正向依据。
func arrivalSource(proofRef string, fallback int64) (int64, error) {
	id, err := per.RecordID(proofRef)
	// 旧历史数字来源直接沿用。
	if err == nil {
		return id, nil
	}
	// 新服务端受控引用不是数字，但不能当作无效来源。
	if strings.HasPrefix(proofRef, "arr:") && fallback > 0 {
		return fallback, nil
	}
	return 0, err
}
