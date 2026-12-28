// 跨公司调入在两侧同份锁内快照上准备原子提交条件，不执行工作、授权或工号写入。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TransferWork 原工作截止或目标首份工作，目标工作号与公司工号分离。
type TransferWork struct {
	Job, Person         int64           // 工作主键和归根后的人员
	Employment, Company string          // 工作号与实际雇主
	Period              orgfacts.Period // 工作有效期间
	Status, Relation    string          // 目标状态和用工关系
}

// TransferNumber 只接收 0030/0031 已核实的原号或本单预留，不从申请读取工号。
type TransferNumber struct {
	Ref    MoveRef // 受理时核准的人员、两侧公司和修订
	Action string  // REUSE 或 RESERVED
	Staff  string  // 目标公司旧号
	HoldID int64   // 目标公司新号数量预留行
}

// CompanyTransfer 输入由同一企业锁内一次加载，禁止填入未经核准的录用来源。
type CompanyTransfer struct {
	Clock         TransferClock                         // 两家公司在同一瞬间各自的业务日
	KnownRelation func(string) bool                     // 调入方对核准用工类型的额外限制，缺失时拒绝
	Jobs          []*ent.HcmPerEmployment               // 本人全部相关工作，含历史和并行
	Target        TransferWork                          // 目标核准工作
	Main          PostMove                              // 跨公司原主岗、新公司首段和待遇
	Other         []MovePost                            // 原工作其他段，含原有兼岗与支援
	Complete      bool                                  // 相关工作、任职及依据均已查全
	Side          func(MoveRef, string) error           // 逐公司重核授权、锁定及原授权关闭条件
	Number        func(MoveRef) (TransferNumber, error) // 只读核实原号或独占预留
}

// TransferPlan 全部核实后作为整体交给同一事务，按原单和修订作幂等回查。
// 0048 待接第 5 批新席位入口，同笔处理 Primary 和 Release，未接时不落库。
type TransferPlan struct {
	Ref            MoveRef        // 双方共同的交接引用
	Source, Target TransferWork   // 原雇佣截止及新雇佣首日
	Primary        PrimaryChange  // 同一日切换的主岗和待遇
	PreviousPay    int64          // 原公司待遇版本
	Ended          []MovePost     // 截至前一日的原兼岗
	Release        []MoveSeat     // 仅实际占用，每个单位一次
	RevokeJob      int64          // 只关闭原工作授权，不向新公司复制
	Number         TransferNumber // 沿用依据或新发号前提
}

// Plan 先验两侧，再核工作日期、薪资、预约、编制与工号。任一步失败均丢弃候选。
func (x CompanyTransfer) Plan(g MoveGuard) (TransferPlan, error) {
	// 只用两家公司的当地日，不能再叠加调用方或宿主机的日期。
	g.Today = x.Clock.earlierDay()
	if err := x.allowed(g); err != nil {
		return TransferPlan{}, err
	}
	source, err := x.source(g.Ref)
	if err != nil {
		return TransferPlan{}, err
	}
	primary, err := x.Main.propose(g)
	if err != nil {
		return TransferPlan{}, err
	}
	return x.handover(g.Ref, source, primary)
}

// handover 预检无写入，失败时原工作及所有名额原样保留。
func (x CompanyTransfer) handover(ref MoveRef, source TransferWork, primary PrimaryChange) (TransferPlan, error) {
	var err error
	plan := TransferPlan{Ref: ref, Source: source, Target: x.Target, Primary: primary, RevokeJob: source.Job, PreviousPay: x.Main.Pay.Previous.ID}
	if err = plan.closeOthers(x.Other); err != nil {
		return TransferPlan{}, err
	}
	plan.Number, err = x.checkedNumber(ref)
	if err != nil {
		return TransferPlan{}, err
	}
	return plan, nil
}

// allowed 不能只凭调出范围查询调入方的雇佣或剩余工号。
func (x CompanyTransfer) allowed(g MoveGuard) error {
	if err := g.ready(); err != nil {
		return err
	}
	r := g.Ref
	if r.Kind != "TRANSFER" || !x.Complete || x.Side == nil || x.Number == nil {
		return roles.ErrConflict
	}
	// 调出与调入的撤权、授权和锁期分别重验。
	for _, company := range []string{r.Company, r.Target} {
		if err := x.Side(r, company); err != nil {
			return err
		}
	}
	return nil
}

// source 复用接收公司在职、未来工作和历史交集判定，原雇佣必须唯一且开放。
func (x CompanyTransfer) source(r MoveRef) (TransferWork, error) {
	if !x.matches(r) {
		return TransferWork{}, roles.ErrConflict
	}
	q := perstore.TransferJobs{Tenant: r.Tenant, Person: x.Target.Person, Job: r.Job, From: r.Company, To: r.Target, Day: r.Day}
	if err := q.Check(x.Jobs); err != nil {
		return TransferWork{}, err
	}
	return x.original(r)
}

// original 从接收公司历史核对已结束的真实日期，不能把倒置区间视作不重叠。
func (x CompanyTransfer) original(r MoveRef) (TransferWork, error) {
	var source TransferWork
	// 新关系号和新主键不能覆盖已有工作，其他公司的有效工作不关闭。
	for _, j := range x.Jobs {
		if j.TenantID != r.Tenant {
			continue
		}
		if j.ID == x.Target.Job || j.EmploymentNo == x.Target.Employment || !x.validHistory(j) {
			return TransferWork{}, roles.ErrConflict
		}
		if j.ID == r.Job && j.PersonID == x.Target.Person {
			source = transferSource(j, r)
		}
	}
	// 原岗和原待遇不能早于所属工作。
	if !moveKeys(source.Employment) || source.Period.From > x.Main.Original.Period.From || source.Period.From > x.Main.Pay.Previous.Period.From {
		return TransferWork{}, roles.ErrConflict
	}
	return source, nil
}

// validHistory 只验证本人与接收方的历史，不因其他公司的无关记录扩大核对范围。
func (x CompanyTransfer) validHistory(j *ent.HcmPerEmployment) bool {
	if j.EmployerKey != x.Target.Company || j.PersonID != x.Target.Person {
		return true
	}
	if j.ValidFrom.IsZero() || j.ValidUntil == nil {
		return false
	}
	span := orgfacts.Period{From: j.ValidFrom.Format(time.DateOnly), Until: j.ValidUntil.Format(time.DateOnly)}
	_, err := per.InclusiveLast(span)
	return err == nil && span.Until <= x.Target.Period.From
}

// transferSource 雇佣末日与主岗一致，按原日期字段还原当地公历日。
func transferSource(j *ent.HcmPerEmployment, r MoveRef) TransferWork {
	span := orgfacts.Period{From: j.ValidFrom.Format(time.DateOnly), Until: r.Day}
	return TransferWork{Job: j.ID, Person: j.PersonID, Employment: j.EmploymentNo, Company: j.EmployerKey, Period: span, Relation: j.RelationKind}
}

// matches 新工作及首段从同一天建立，不承接原公司的未来预约。
func (x CompanyTransfer) matches(r MoveRef) bool {
	w := x.Target
	if w.Company != r.Target || w.Job <= 0 || w.Job == r.Job || !moveKeys(w.Employment, w.Relation) {
		return false
	}
	if !per.IsKnownRelation(w.Relation) || x.KnownRelation == nil || !x.KnownRelation(w.Relation) {
		return false
	}
	if w.Status != "PROBATION" && w.Status != "REGULAR" {
		return false
	}
	return x.matchesPeriod(r)
}

// matchesPeriod 调入工作和接收主岗同日开始，不能沿用原公司的待遇期间。
func (x CompanyTransfer) matchesPeriod(r MoveRef) bool {
	w, p := x.Target, x.Main
	if w.Period.From != r.Day || w.Period.Until != "" || w.Job != p.Target.Job || w.Company != p.Target.Company || w.Period != p.Target.Period {
		return false
	}
	// 跨公司须另起本工作待遇轴，即使单位和金额沿用。
	return p.Pay != nil && p.Pay.Next.Period.Until == "" && p.Original.Period.Until == ""
}

// checkedNumber 缺原号归属或本单预留时不降级为发新号，保留工号服务的业务错误。
func (x CompanyTransfer) checkedNumber(r MoveRef) (TransferNumber, error) {
	n, err := x.Number(r)
	if err != nil {
		return TransferNumber{}, err
	}
	if n.Ref != r {
		return TransferNumber{}, roles.ErrConflict
	}
	// 原号保留原文，新号只查数量预留。
	if n.Action == "REUSE" && moveKeys(n.Staff) && n.HoldID == 0 {
		return n, nil
	}
	if n.Action == "RESERVED" && n.Staff == "" && n.HoldID > 0 {
		return n, nil
	}
	return TransferNumber{}, roles.ErrConflict
}

// TransferClock 从服务端同一时刻读取双方核准账套时区，不接受客户端换算的日期。
type TransferClock struct {
	At             time.Time // 锁内核实时刻
	Source, Target string    // 调出与接收公司业务时区
}

// earlierDay 两侧中较早的当地日也已到期，才允许按原批准日共同生效。
func (c TransferClock) earlierDay() string {
	if c.At.IsZero() {
		return ""
	}
	var day string
	// 两侧分别取业务日，不沿用调出方的当天日期。
	for _, zone := range []string{c.Source, c.Target} {
		if zone == "" || zone == "Local" {
			return ""
		}
		location, err := time.LoadLocation(zone)
		if err != nil {
			return ""
		}
		// 公历日固定为四位年与两位月、日。
		if local := c.At.In(location).Format(time.DateOnly); day == "" || local < day {
			day = local
		}
	}
	return day
}
