// 原单当前修订上独立追加实到或亲验，调用方已取得企业与身份锁并核准范围。
package data

import (
	"context"
	"crypto/rand"
	"math"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	root "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	event "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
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

// ArrivalWrite 由办理服务在锁内核准的本人、来源、当前授权和原单，禁止从请求直接反序列化。
type ArrivalWrite struct {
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
	Source     int64         // 已核来源凭据，跨单保持同一引用
	Basis      string        // 当前核准依据摘要
	Actual     string        // 实到业务日
	Zone       string        // 核准业务时区
	At         time.Time     // 记录时刻
	Inspection *ArrivalVisit // 实到为空，亲验指明原记录
}

// AppendArrival 仅记首次报到及其亲验，不建执行、不改计划、不占号额。调用方处理未知结果并控制整笔提交。
func AppendArrival(ctx context.Context, tx *ent.Tx, w ArrivalWrite) (*ent.HcmPerArrival, error) {
	if tx == nil || !w.valid() {
		return nil, roles.ErrInvalid
	}
	d, err := w.lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 先核本单可见性，再核同命令重放。
	if previous, err := w.replay(ctx, tx); err != nil || previous != nil {
		return previous, err
	}
	if d.Version != w.Expected {
		return nil, roles.ErrConflict
	}
	if w.Inspection == nil {
		return w.report(ctx, tx, d)
	}
	return w.inspect(ctx, tx, d)
}

// valid 本单、来源、办理人和时区均取自上游锁内核准结果。
func (w ArrivalWrite) valid() bool {
	if w.Tenant <= 0 || w.Book <= 0 || w.Store <= 0 || w.Case <= 0 || w.Revision <= 0 || w.Expected <= 0 || w.Expected == math.MaxInt64 {
		return false
	}
	return w.Command > 0 && w.Source > 0 && w.Company != "" && digestOK(w.Basis) && w.validDay()
}

// validDay 补记与亲验分别核实，不能早于实到地当天零点。
func (w ArrivalWrite) validDay() bool {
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

// lock 在企业锁内按原单、当前批准修订、办理稿顺序复验，不使用另单的批准。
func (w ArrivalWrite) lock(ctx context.Context, tx *ent.Tx) (*ent.HcmPerDocket, error) {
	if err := w.reporter(ctx, tx); err != nil {
		return nil, err
	}
	c, err := tx.HcmCase.Query().Where(root.ID(w.Case), root.TenantID(w.Tenant), root.BookID(w.Book), root.CompanyKey(w.Company), root.BusinessCode("PER")).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	_, err = tx.HcmRevision.Query().Where(rev.ID(w.Revision), rev.TenantID(w.Tenant), rev.BookID(w.Book), rev.CaseID(w.Case),
		rev.RevisionNo(c.CurrentNo), rev.FormKey("entry"), rev.SubjectKey(w.Subject), rev.ApprovalState("APPROVED")).ForUpdate().Only(ctx)
	if err != nil {
		return nil, err
	}
	// 接手后经办人与实际查验人可能不同，本步不拿经办人替代到岗资格。
	return tx.HcmPerDocket.Query().Where(docket.TenantID(w.Tenant), docket.BookID(w.Book), docket.CaseID(w.Case), docket.RevisionID(w.Revision),
		docket.Kind("ENTRY"), docket.Stage("PENDING_ARRIVAL"), docket.CompanyKey(w.Company), docket.OrgID(w.Store), docket.SubjectKey(w.Subject)).ForUpdate().Only(ctx)
}

// replay 同一命令可在实到和亲验各记一次，异义重放不得返回另一笔事实。
func (w ArrivalWrite) replay(ctx context.Context, tx *ent.Tx) (*ent.HcmPerArrival, error) {
	kind := "PRESENT"
	if w.Inspection != nil {
		kind = "INSPECT"
	}
	row, err := tx.HcmPerArrival.Query().Where(event.TenantID(w.Tenant), event.BookID(w.Book), event.CaseID(w.Case),
		event.CommandID(w.Command), event.Kind(kind)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 同命令同类事件也必须匹配原事实及核准依据。
	if !w.same(row) {
		return nil, roles.ErrConflict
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
	if row.ActualDay == nil || row.ActualDay.Format(time.DateOnly) != w.Actual || row.BasisDigest != w.Basis || row.ProofRef != strconv.FormatInt(w.Source, 10) {
		return false
	}
	// 持久库时间精度为微秒。
	s := w.Inspection
	return s == nil || row.PriorID != nil && *row.PriorID == s.ID && row.EpisodeKey == s.Episode && row.FactNo == s.Edition+1 &&
		row.InspectedAt != nil && row.InspectedAt.Equal(s.At.Truncate(time.Microsecond))
}

// report 原单已有事实、或同人同公司另一单已使用该来源时，须走核实、更正或重开。
func (w ArrivalWrite) report(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*ent.HcmPerArrival, error) {
	if err := w.unused(ctx, tx); err != nil {
		return nil, err
	}
	builder := w.builder(tx).SetKind("PRESENT").SetEpisodeKey(rand.Text()).SetFactNo(1)
	return w.append(ctx, tx, d, builder)
}

// unused 同一来源仅在整家企业的本人及公司范围判重。
func (w ArrivalWrite) unused(ctx context.Context, tx *ent.Tx) error {
	var refs []int64
	err := tx.HcmPerArrival.Query().Where(event.TenantID(w.Tenant), event.Or(event.CaseID(w.Case),
		event.And(event.Kind("PRESENT"), event.ProofRef(strconv.FormatInt(w.Source, 10))))).Select(event.FieldCaseID).Scan(ctx, &refs)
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

// inspect 仅首次有效查验可接当前实到，后续重签须等原尝试封存后单独核实。
func (w ArrivalWrite) inspect(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*ent.HcmPerArrival, error) {
	row, err := tx.HcmPerArrival.Query().Where(event.TenantID(w.Tenant), event.BookID(w.Book), event.CaseID(w.Case)).
		Order(ent.Desc(event.FieldFactNo), ent.Desc(event.FieldID)).First(ctx)
	if err != nil {
		return nil, err
	}
	s := w.Inspection
	if row.Kind != "PRESENT" || row.RevisionID != w.Revision || row.ID != s.ID || row.FactNo != s.Edition || row.EpisodeKey != s.Episode ||
		row.ActualDay == nil || row.ActualDay.Format(time.DateOnly) != w.Actual || row.CreatedAt.After(w.At) {
		return nil, roles.ErrConflict
	}
	// 亲验不得回写实到时刻和日期。
	builder := w.builder(tx).SetKind("INSPECT").SetEpisodeKey(s.Episode).SetPriorID(s.ID).SetFactNo(s.Edition + 1).SetInspectedAt(s.At.Truncate(time.Microsecond))
	return w.append(ctx, tx, d, builder)
}

// builder 日期已在入口按业务日验证，数据库 date 不按机器时区转换。
func (w ArrivalWrite) builder(tx *ent.Tx) *ent.HcmPerArrivalCreate {
	b := tx.HcmPerArrival.Create().SetTenantID(w.Tenant).SetBookID(w.Book).SetCaseID(w.Case).SetRevisionID(w.Revision).
		SetMemberID(w.Member).SetBindingID(w.Binding).SetActorKey(w.Actor).SetCommandID(w.Command).SetBasisDigest(w.Basis).
		SetProofRef(strconv.FormatInt(w.Source, 10)).SetCreatedAt(w.At.Truncate(time.Microsecond))
	if w.Principal != "" {
		b.SetPrincipalKey(w.Principal)
	}
	return b
}

// append 只提升持有单据的版本，保留有效日期、步骤和原批准内容。
func (w ArrivalWrite) append(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, b *ent.HcmPerArrivalCreate) (*ent.HcmPerArrival, error) {
	day, err := time.Parse(time.DateOnly, w.Actual)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	row, err := b.SetActualDay(day).Save(ctx)
	if err != nil {
		return nil, err
	}
	err = tx.HcmPerDocket.UpdateOne(d).Where(docket.Version(w.Expected), docket.RevisionID(w.Revision)).AddVersion(1).SetUpdatedAt(w.At).Exec(ctx)
	if err != nil {
		return nil, err
	}
	return row, nil
}
