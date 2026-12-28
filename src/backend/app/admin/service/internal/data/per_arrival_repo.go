// 原单当前修订上独立追加实到或亲验，调用方已取得企业与身份锁并核准范围。
package data

import (
	"context"
	"crypto/rand"
	"math"
	"strconv"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	root "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	event "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	attempt "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ArrivalVisit 亲验引用当前真实报到，不能从计划日或口头消息推补。
type ArrivalVisit struct {
	ID      int64     // 已保存的报到记录
	Edition int64     // 报到版
	Episode string    // 同一次报到的永久键
	At      time.Time // 亲自核对时间
}

// ArrivalView 在原事务用当前会话核准原单的查看权，办理稿仅提供企业、账套、原单、当前修订、公司、门店和主体。
type ArrivalView func(context.Context, *ent.Tx, *ent.HcmPerDocket) error

// ArrivalWrite 由办理服务在锁内核准的本人、来源、当前授权和原单，禁止从请求直接反序列化。
type ArrivalWrite struct {
	Session    roles.Actor   `json:"-"` // 由平台验证的当前账号和会话代次
	Tenant     int64         // 企业
	Book       int64         // 办理账套
	Company    string        // 法定雇主
	Store      int64         // 查验门店
	Subject    string        // 已核本人
	Case       int64         // 入职原单
	Revision   int64         // 已批修订
	Expected   int64         // 预期办理稿版本
	Member     int64         // 实际经办
	Binding    int64         // 当前绑定
	Actor      string        // 实际自然人
	Principal  string        // 委托人
	Command    int64         // 已受理命令
	Source     int64         // 旧来源编号，兼容既有调用；新入口使用 Proof
	Proof      string        // 服务端生成的受控来源引用
	Basis      string        // 当前核准依据摘要
	Actual     string        // 实到业务日；消息、核实和失效为空
	Reported   string        // 消息所指当地业务日
	Zone       string        // 核准业务时区
	At         time.Time     // 记录时刻
	Kind       string        // 事实类别，空值按实到处理
	Prior      int64         // 指向原消息或原事实
	Episode    string        // 原事实所属报到键
	ReasonRef  int64         // 受控说明引用
	Inspection *ArrivalVisit // 实到为空，亲验指明原记录
	CheckView  ArrivalView   `json:"-"` // 历史回读必须重新核权
}

// AppendArrival 仅记首次报到及历次亲验，不建执行、不改计划、不占号额。调用方处理未知结果并控制整笔提交。
func AppendArrival(ctx context.Context, tx *ent.Tx, w ArrivalWrite) (*ent.HcmPerArrival, error) {
	if tx == nil || !w.valid() {
		return nil, roles.ErrInvalid
	}
	a := w.Session
	if w.Tenant != int64(a.TenantID) || w.Book != a.BookID || w.Member != int64(a.MembershipID) {
		return nil, roles.ErrForbidden
	}
	op := EntryOperator{Actor: a, Binding: w.Binding, Person: w.Actor, At: w.At}
	if err := op.Lock(ctx, tx, w.Revision, nil); err != nil {
		return nil, err
	}
	return w.appendLocked(ctx, tx)
}

// appendLocked 仅在企业与同根原单均锁定后，区分原命令回查与新报到。
func (w ArrivalWrite) appendLocked(ctx context.Context, tx *ent.Tx) (*ent.HcmPerArrival, error) {
	c, err := w.lockCase(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 原单串行化后先查同命令。历史回读不依赖当前批准或待到岗步骤。
	if previous, err := w.replay(ctx, tx); err != nil || previous != nil {
		return previous, err
	}
	return w.write(ctx, tx, c.CurrentNo)
}

// write 只有尚无对应事实的命令才校验当前批准、待到岗步骤与预期版本。
func (w ArrivalWrite) write(ctx context.Context, tx *ent.Tx, current int32) (*ent.HcmPerArrival, error) {
	d, err := w.lockCurrent(ctx, tx, current)
	if err != nil {
		return nil, err
	}
	if d.Version != w.Expected {
		return nil, roles.ErrConflict
	}
	// 实到、仅有消息和每次有效亲验分别留证。
	switch w.factKind() {
	case "MESSAGE":
		return w.message(ctx, tx, d)
	case "INSPECT":
		return w.inspect(ctx, tx, d)
	case "VERIFY", "INVALID":
		return w.resolveMessage(ctx, tx, d)
	case "OBJECTION", "MISMATCH":
		return w.issue(ctx, tx, d)
	}
	return w.report(ctx, tx, d)
}

// factKind 事实类别只认实到、消息、亲验、异议、核实和失效；旧调用方只给亲验指向时仍按亲验处理。
func (w ArrivalWrite) factKind() string {
	switch w.Kind {
	case "":
		if w.Inspection != nil {
			return "INSPECT"
		}
		return "REPORT"
	case "REPORT", "MESSAGE", "INSPECT", "VERIFY", "INVALID", "OBJECTION", "MISMATCH":
		return w.Kind
	}
	return ""
}

// valid 本单、来源、办理人和时区均取自上游锁内核准结果。
func (w ArrivalWrite) valid() bool {
	if w.Tenant <= 0 || w.Book <= 0 || w.Store <= 0 || w.Case <= 0 || w.Revision <= 0 || w.Expected <= 0 || w.Expected == math.MaxInt64 {
		return false
	}
	kind := w.factKind()
	if kind == "" || (kind == "INSPECT") != (w.Inspection != nil) || !w.validRef() {
		return false
	}
	return w.Command > 0 && w.Company != "" && digestOK(w.Basis) && w.validDay(kind)
}

// validRef 新事实必须带受控引用，旧调用仍按正整数来源编号兼容。
func (w ArrivalWrite) validRef() bool {
	if w.Proof != "" {
		return len(w.Proof) <= 128 && strings.TrimSpace(w.Proof) == w.Proof && !strings.ContainsAny(w.Proof, "\r\n")
	}
	return w.Source > 0
}

// validDay 实到和亲验按当地业务日核时刻；消息只核所指业务日，核实和失效不写实际日。
func (w ArrivalWrite) validDay(kind string) bool {
	switch kind {
	case "MESSAGE":
		return w.messageDay()
	case "VERIFY", "INVALID":
		return w.Actual == "" && w.Reported == "" && w.Prior > 0 && w.Episode != "" && w.ReasonRef > 0
	case "OBJECTION", "MISMATCH":
		return w.Actual == "" && w.Reported == "" && w.Prior == 0 && w.ReasonRef > 0
	default:
		return w.visitDay()
	}
}

// messageDay 消息所指日期必须是真实业务日，不能写成实际到岗日。
func (w ArrivalWrite) messageDay() bool {
	if w.Actual != "" || w.Inspection != nil || w.Prior != 0 || w.Reported == "" {
		return false
	}
	_, err := per.BusinessPeriod(w.Reported, w.Reported)
	return err == nil
}

// visitDay 补记与亲验分别核实，不能早于实到地当天零点。
func (w ArrivalWrite) visitDay() bool {
	if w.Actual == "" || w.Reported != "" || w.Prior != 0 {
		return false
	}
	period, err := per.BusinessPeriod(w.Actual, w.Actual)
	if err != nil {
		return false
	}
	start, _, err := per.PeriodBounds(period, w.Zone)
	if err != nil || w.At.IsZero() || w.At.Before(start) {
		return false
	}
	v := w.Inspection
	return v == nil || v.ID > 0 && v.Edition > 0 && v.Edition < math.MaxInt64 && v.Episode != "" && !v.At.Before(start) && !v.At.After(w.At)
}

// reporter 已由上游锁定并核准授权，另防本人、委托人或借绑替签。
func (w ArrivalWrite) reporter(ctx context.Context, tx *ent.Tx) error {
	g := per.ProfileGrant{Actor: w.Actor, Principal: w.Principal}
	if w.Member <= 0 || w.Binding <= 0 || w.Actor == w.Principal || !g.Independent(nil, []string{w.Subject}) {
		return roles.ErrForbidden
	}
	ok, err := tx.HcmPersonBinding.Query().Where(binding.ID(w.Binding), binding.PersonKey(w.Actor), binding.EndedAtIsNil(), binding.BoundAtLTE(w.At)).Exist(ctx)
	if err == nil && !ok {
		return roles.ErrForbidden
	}
	return err
}

// lockCase 回读和新写先复核当前绑定并锁定同一原单，防止并发重试同时查空。
func (w ArrivalWrite) lockCase(ctx context.Context, tx *ent.Tx) (*ent.HcmCase, error) {
	if err := w.reporter(ctx, tx); err != nil {
		return nil, err
	}
	return tx.HcmCase.Query().Where(root.ID(w.Case), root.TenantID(w.Tenant), root.BookID(w.Book), root.CompanyKey(w.Company), root.BusinessCode("PER")).ForUpdate().Only(ctx)
}

// scope 回读和写入都要求是同一入职单、公司、门店和办理对象。
func (w ArrivalWrite) scope(tx *ent.Tx) *ent.HcmPerDocketQuery {
	return tx.HcmPerDocket.Query().Where(docket.TenantID(w.Tenant), docket.BookID(w.Book), docket.CaseID(w.Case),
		docket.Kind("ENTRY"), docket.CompanyKey(w.Company), docket.OrgID(w.Store), docket.SubjectKey(w.Subject))
}

// lockCurrent 新写始终按原单、现行批准修订、办理稿的顺序加锁。
func (w ArrivalWrite) lockCurrent(ctx context.Context, tx *ent.Tx, current int32) (*ent.HcmPerDocket, error) {
	row, err := tx.HcmRevision.Query().Where(rev.ID(w.Revision), rev.TenantID(w.Tenant), rev.BookID(w.Book), rev.CaseID(w.Case),
		rev.RevisionNo(current), rev.FormKey("entry"), rev.ApprovalState("APPROVED")).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	// 来源修订记录门店，直接登记记录本人。沿用发单校验，再按办理单同时核门店和本人。
	issue := EntryIssue{Store: uint32(w.Store), Registration: EntryRegistration{Subject: w.Subject}}
	if w.Store > math.MaxUint32 || !issue.subjectMatches(row) {
		return nil, roles.ErrConflict
	}
	// 接手后经办人与实际查验人可能不同，本步不拿经办人替代到岗资格。
	q := w.scope(tx).Where(docket.RevisionID(w.Revision))
	d, err := q.ForUpdate().Only(ctx)
	if err == nil && !ArrivalWindow(d.Stage, w.factKind()) {
		return nil, roles.ErrConflict
	}
	return d, err
}

// replay 同一命令可在实到、消息和亲验各记一次，异义重放不得返回另一笔事实。
func (w ArrivalWrite) replay(ctx context.Context, tx *ent.Tx) (*ent.HcmPerArrival, error) {
	row, err := tx.HcmPerArrival.Query().Where(event.TenantID(w.Tenant), event.BookID(w.Book), event.CaseID(w.Case),
		event.CommandID(w.Command), event.Kind(w.factKind())).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return w.readBack(ctx, tx, row)
}

// readBack 先复验查看权再比对原命令内容，不能沿用历史办理权限。
func (w ArrivalWrite) readBack(ctx context.Context, tx *ent.Tx, row *ent.HcmPerArrival) (*ent.HcmPerArrival, error) {
	if w.CheckView == nil {
		return nil, roles.ErrForbidden
	}
	d, err := w.scope(tx).Select(docket.FieldTenantID, docket.FieldBookID, docket.FieldCaseID, docket.FieldRevisionID,
		docket.FieldCompanyKey, docket.FieldOrgID, docket.FieldSubjectKey).Only(ctx)
	if err != nil {
		return nil, err
	}
	if err := w.CheckView(ctx, tx, d); err != nil {
		return nil, err
	}
	// 同命令同类事件也必须匹配原事实及核准依据。
	if !w.same(row) {
		return nil, roles.ErrConflict
	}
	// 重签时事实序号不再紧邻报到，必须按原始报到行核版。
	if w.Inspection != nil {
		if err = w.checkReport(ctx, tx); err != nil {
			return nil, err
		}
	}
	return row, nil
}

// same 记录时刻由服务端给出，重试不覆盖原时刻。亲验必须是同一人同次现场核对。
func (w ArrivalWrite) same(row *ent.HcmPerArrival) bool {
	principal := ""
	if row.PrincipalKey != nil {
		principal = *row.PrincipalKey
	}
	if row.RevisionID != w.Revision || row.MemberID != w.Member || row.BindingID != w.Binding || row.ActorKey != w.Actor || principal != w.Principal {
		return false
	}
	if row.BasisDigest != w.Basis || row.ProofRef != w.proofRef() {
		return false
	}
	return w.sameFact(row) && w.sameInspection(row)
}

// proofRef 新写使用服务端受控引用，旧调用仍按来源编号落库。
func (w ArrivalWrite) proofRef() string {
	if w.Proof != "" {
		return w.Proof
	}
	return strconv.FormatInt(w.Source, 10)
}

// sameFact 重放核对实际日、消息关联、结果和说明引用，不允许换义复写。
func (w ArrivalWrite) sameFact(row *ent.HcmPerArrival) bool {
	kind := w.factKind()
	// 消息、异议、核实和失效不带实际到岗日，改用共同的无实际日核对。
	if kind == "MESSAGE" || kind == "VERIFY" || kind == "INVALID" || kind == "OBJECTION" || kind == "MISMATCH" {
		return w.sameResolved(row)
	}
	// 实到和亲验仍改写实际业务日，只有首次报到不得来自后继事实。
	if row.ActualDay == nil || row.ActualDay.Format(time.DateOnly) != w.Actual {
		return false
	}
	return kind != "REPORT" || row.PriorID == nil
}

// sameResolved 核对无实际日事实的原事实指向、报到键和说明引用。
func (w ArrivalWrite) sameResolved(row *ent.HcmPerArrival) bool {
	// 任何无实际日事实都不得回写实际到岗日。
	if row.ActualDay != nil {
		return false
	}
	// 核实或失效必须指向同一条原事实和报到键。
	if w.Prior > 0 && (row.PriorID == nil || *row.PriorID != w.Prior || row.EpisodeKey != w.Episode) {
		return false
	}
	// 带说明的事实重放必须对齐原密封说明引用。
	if w.ReasonRef > 0 && (row.ReasonRef == nil || *row.ReasonRef != w.ReasonRef) {
		return false
	}
	return true
}

// sameInspection 仅有原亲验时核对版号和持久库的微秒时刻。
func (w ArrivalWrite) sameInspection(row *ent.HcmPerArrival) bool {
	s := w.Inspection
	return s == nil || row.PriorID != nil && *row.PriorID == s.ID && row.EpisodeKey == s.Episode && row.FactNo > s.Edition &&
		row.InspectedAt != nil && row.InspectedAt.Equal(s.At.Truncate(time.Microsecond))
}

// report 原单已有事实、或同人同公司另一单已使用该来源时，须走核实、更正或重开。
func (w ArrivalWrite) report(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*ent.HcmPerArrival, error) {
	if err := w.unused(ctx, tx); err != nil {
		return nil, err
	}
	builder := w.builder(tx).SetKind("REPORT").SetEpisodeKey(rand.Text()).SetFactNo(1)
	return w.append(ctx, tx, d, builder)
}

// message 每条来源独立留证待核，不写实际日、不改计划日期和号额。
func (w ArrivalWrite) message(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*ent.HcmPerArrival, error) {
	builder := w.builder(tx).SetKind("MESSAGE").SetEpisodeKey(rand.Text()).SetFactNo(1)
	return w.append(ctx, tx, d, builder)
}

// issue 对不上或本人异议独立留证，不改写报到、亲验或实际到岗日。
func (w ArrivalWrite) issue(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*ent.HcmPerArrival, error) {
	builder := w.builder(tx).SetKind(w.factKind()).SetEpisodeKey(rand.Text()).SetFactNo(1)
	return w.append(ctx, tx, d, builder)
}

// resolveMessage 核实或失效追加事实并指向原消息，不改写原行，也不重复处置。
func (w ArrivalWrite) resolveMessage(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*ent.HcmPerArrival, error) {
	prior, err := w.factPrior(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 只核实原消息本身，原消息的报到键和事实号保持不可变。
	if prior.EpisodeKey != w.Episode {
		return nil, roles.ErrConflict
	}
	used, err := w.factUsed(ctx, tx, prior.ID)
	if err != nil || used {
		if err == nil {
			err = roles.ErrConflict
		}
		return nil, err
	}
	// 追加的核实或失效行沿用原消息报到键并指向原消息。
	builder := w.builder(tx).SetKind(w.factKind()).SetEpisodeKey(prior.EpisodeKey).SetPriorID(prior.ID).SetFactNo(prior.FactNo + 1)
	return w.append(ctx, tx, d, builder)
}

// factPrior 核实或失效只能指向当前修订内已存在的消息、对不上或本人异议事实。
func (w ArrivalWrite) factPrior(ctx context.Context, tx *ent.Tx) (*ent.HcmPerArrival, error) {
	row, err := tx.HcmPerArrival.Query().Where(event.TenantID(w.Tenant), event.BookID(w.Book), event.CaseID(w.Case),
		event.RevisionID(w.Revision), event.ID(w.Prior), event.KindIn("MESSAGE", "OBJECTION", "MISMATCH")).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrConflict
	}
	return row, err
}

// factUsed 每条原事实只允许追加一次核实或失效结论。
func (w ArrivalWrite) factUsed(ctx context.Context, tx *ent.Tx, id int64) (bool, error) {
	return tx.HcmPerArrival.Query().Where(event.TenantID(w.Tenant), event.BookID(w.Book), event.CaseID(w.Case),
		event.RevisionID(w.Revision), event.PriorID(id), event.KindIn("VERIFY", "INVALID")).Exist(ctx)
}

// unused 同单已有报到或亲验不得再报；兼查相同受控引用，页面来源编号仅作说明，不参与判重。
func (w ArrivalWrite) unused(ctx context.Context, tx *ent.Tx) error {
	var refs []int64
	err := tx.HcmPerArrival.Query().Where(event.TenantID(w.Tenant), event.Or(
		event.And(event.CaseID(w.Case), event.KindIn("REPORT", "INSPECT")),
		event.And(event.Kind("REPORT"), event.ProofRef(w.proofRef())))).Select(event.FieldCaseID).Scan(ctx, &refs)
	if err != nil || len(refs) == 0 {
		return err
	}
	// 在企业锁内批量反查全部来源，不能按当前账套可见范围删减。
	found, err := tx.HcmPerDocket.Query().Where(docket.TenantID(w.Tenant), docket.CaseIDIn(refs...), docket.Kind("ENTRY"),
		docket.CompanyKey(w.Company), docket.SubjectKey(w.Subject)).Exist(ctx)
	if err == nil && found {
		return roles.ErrConflict
	}
	return err
}

// inspect 亲验始终指向实到原版，事实序号按本次报到的历史向后追加。
func (w ArrivalWrite) inspect(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*ent.HcmPerArrival, error) {
	// 亲验序号只沿原报到所在报到键追加，不受并存消息与核实事实影响。
	row, err := tx.HcmPerArrival.Query().Where(event.TenantID(w.Tenant), event.BookID(w.Book), event.CaseID(w.Case),
		event.EpisodeKey(w.Inspection.Episode)).Order(ent.Desc(event.FieldFactNo), ent.Desc(event.FieldID)).First(ctx)
	if err != nil {
		return nil, err
	}
	if err = w.checkReport(ctx, tx); err != nil {
		return nil, err
	}
	if err = w.nextVisit(ctx, tx, row); err != nil {
		return nil, err
	}
	// 亲验不得回写实到时刻和日期。
	s := w.Inspection
	builder := w.builder(tx).SetKind("INSPECT").SetEpisodeKey(s.Episode).SetPriorID(s.ID).SetFactNo(row.FactNo + 1).SetInspectedAt(s.At.Truncate(time.Microsecond))
	return w.append(ctx, tx, d, builder)
}

// checkReport 初验、重验与回读都核对同一条不可变报到，不从亲验序号倒推。
func (w ArrivalWrite) checkReport(ctx context.Context, tx *ent.Tx) error {
	s := w.Inspection
	ok, err := tx.HcmPerArrival.Query().Where(event.TenantID(w.Tenant), event.BookID(w.Book), event.CaseID(w.Case), event.RevisionID(w.Revision),
		event.ID(s.ID), event.Kind("REPORT"), event.FactNo(s.Edition), event.EpisodeKey(s.Episode), event.CreatedAtLTE(w.At)).Exist(ctx)
	if err == nil && !ok {
		return roles.ErrConflict
	}
	return err
}

// nextVisit 只有最近一次亲验对应的尝试明确作废后才允许再次签署。
func (w ArrivalWrite) nextVisit(ctx context.Context, tx *ent.Tx, row *ent.HcmPerArrival) error {
	s := w.Inspection
	if row.RevisionID != w.Revision || row.EpisodeKey != s.Episode || row.FactNo == math.MaxInt64 ||
		row.ActualDay == nil || row.ActualDay.Format(time.DateOnly) != w.Actual || row.CreatedAt.After(w.At) {
		return roles.ErrConflict
	}
	if row.ID == s.ID {
		return nil
	}
	// 旧签名、他次报到或中途更正均不能直接代替本次亲验。
	if row.Kind != "INSPECT" || row.PriorID == nil || *row.PriorID != s.ID || row.InspectedAt == nil || !s.At.Truncate(time.Microsecond).After(*row.InspectedAt) {
		return roles.ErrConflict
	}
	return w.requireInvalid(ctx, tx, row)
}

// requireInvalid 锁定原单后按最新尝试判定，不能从历史记录中挑选已作废的一次。
func (w ArrivalWrite) requireInvalid(ctx context.Context, tx *ent.Tx, row *ent.HcmPerArrival) error {
	s := w.Inspection
	last, err := tx.HcmPerArrivalCheck.Query().Where(attempt.TenantID(w.Tenant), attempt.BookID(w.Book), attempt.CaseID(w.Case)).
		Order(ent.Desc(attempt.FieldID)).First(ctx)
	if ent.IsNotFound(err) || err == nil && (last.State != "INVALID" || last.RevisionID != w.Revision || last.ArrivalID != s.ID ||
		last.InspectionID == nil || *last.InspectionID != row.ID || last.CreatedAt.After(s.At)) {
		return roles.ErrConflict
	}
	return err
}

// builder 日期已在入口按业务日验证，数据库 date 不按机器时区转换。
func (w ArrivalWrite) builder(tx *ent.Tx) *ent.HcmPerArrivalCreate {
	b := tx.HcmPerArrival.Create().SetTenantID(w.Tenant).SetBookID(w.Book).SetCaseID(w.Case).SetRevisionID(w.Revision).
		SetMemberID(w.Member).SetBindingID(w.Binding).SetActorKey(w.Actor).SetCommandID(w.Command).SetBasisDigest(w.Basis).
		SetProofRef(w.proofRef()).SetCreatedAt(w.At.Truncate(time.Microsecond))
	if w.Principal != "" {
		b.SetPrincipalKey(w.Principal)
	}
	if w.ReasonRef > 0 {
		b.SetReasonRef(w.ReasonRef)
	}
	return b
}

// append 实到和亲验写入实际日，消息、核实和失效只写各自事实并提升版本。
func (w ArrivalWrite) append(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, b *ent.HcmPerArrivalCreate) (*ent.HcmPerArrival, error) {
	kind := w.factKind()
	// 只有实到和亲验写入实际日，其余事实保持实际日为空。
	if kind == "REPORT" || kind == "INSPECT" {
		day, err := time.Parse(time.DateOnly, w.Actual)
		if err != nil {
			return nil, roles.ErrInvalid
		}
		b.SetActualDay(day)
	}
	// 新增事实后同事务提升办理稿版本。
	row, err := b.Save(ctx)
	if err != nil {
		return nil, err
	}
	// 预期版本失配时整体回滚，不能留下无版本变化的事实。
	err = tx.HcmPerDocket.UpdateOne(d).Where(docket.Version(w.Expected), docket.RevisionID(w.Revision)).AddVersion(1).SetUpdatedAt(w.At).Exec(ctx)
	if err != nil {
		return nil, err
	}
	return row, nil
}

// ArrivalWindow 日期申请在审时仍可如实记报到，不能将计划改为亲验。
func ArrivalWindow(stage, kind string) bool {
	switch stage {
	case "ARRIVAL", "ARRIVAL_PLAN", DateApproved, "DATE_WITHDRAWN", "DATE_RETURNED", "DATE_STOPPED":
		return true
	case DateApproving:
		return kind == "REPORT" || kind == "OBJECTION" || kind == "MISMATCH"
	}
	return false
}
