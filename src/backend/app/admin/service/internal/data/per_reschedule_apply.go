// 改期落实按日期差集、原锁期和指令代切换在同一事务内写入。
package data

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// DateSpan 改期前后两个业务日，均按公司当地自然日表示。
type DateSpan struct {
	Original string // 原单已落实的有效日
	Next     string // 本次申请的新日
}

// Additions 早到只新增原日之前的日段，左闭右开且不含原日。
func (s DateSpan) Additions() (orgfacts.Period, bool) {
	// 同日、晚到或缺失日期都没有新增日。
	if s.Next >= s.Original {
		return orgfacts.Period{}, false
	}
	return halfOpen41(s.Next, s.Original)
}

// Released 晚到只释放原日到新日前一日的日段，左闭右开且不含新日。
func (s DateSpan) Released() (orgfacts.Period, bool) {
	// 同日、早到或缺失日期都没有可退日段。
	if s.Next <= s.Original {
		return orgfacts.Period{}, false
	}
	return halfOpen41(s.Original, s.Next)
}

// halfOpen41 首日含、末日不含，严格格式和真实公历由业务期间统一校验。
func halfOpen41(first, until string) (orgfacts.Period, bool) {
	if first == "" || until == "" {
		return orgfacts.Period{}, false
	}
	p, err := per.BusinessPeriod(first, until)
	if err != nil {
		return orgfacts.Period{}, false
	}
	p.Until = until
	return p, true
}

// DateLockQuery 一次锁期读取的范围，公司与归属均由锁内原单给出。
type DateLockQuery struct {
	Business string            // 冻结的处理分类
	Period   orgfacts.Period   // 本次实际改写的半开期间
	Aliases  map[string]string // 企业核准的归属
	At       time.Time         // 事务内业务时刻
}

// ReadDateLocks 直接复用执行时读锁期的同一函数，提交与执行看到同一结果。
func ReadDateLocks(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, q DateLockQuery) ([]*ent.HcmPerPeriodLock, error) {
	if tx == nil || d == nil || q.Business == "" || q.Period.From == "" || q.At.IsZero() {
		return nil, flow.ErrInvalid
	}
	w := &perstore.ExecutionPeriods{Business: q.Business, Companies: []string{d.CompanyKey}, From: firstDay41(q.Period.From), Aliases: q.Aliases}
	// 空上界表示本次改写只有首日，不额外限制锁的止日。
	if !q.At.IsZero() && q.Period.Until != "" {
		until := firstDay41(q.Period.Until)
		w.Until = &until
	}
	rec := perstore.ExecutionRecord{Docket: d, At: q.At}
	if err := rec.Periods(ctx, tx, w); err != nil {
		return nil, err
	}
	return w.Locks, nil
}

// firstDay41 把业务日转成当地零点，只用于与锁期的日期比较。
func firstDay41(day string) time.Time {
	t, err := time.ParseInLocation(time.DateOnly, day, time.UTC)
	if err != nil {
		return time.Time{}
	}
	return t
}

// DateApply 一次改期落实所需的原单范围、指令切换和当前阶段。
type DateApply struct {
	Scope  RescheduleScope   // 原单、账套与企业
	Switch InstructionSwitch // 已批准改期执行与新有效日
	From   string            // 页面读到的当前阶段
}

// DateApplyResult 落实结果只回阶段和新指令代，受阻时不返回任何指令。
type DateApplyResult struct {
	Stage       string                 // 落实后的原单阶段
	Instruction *ent.HcmPerInstruction // 已切换的新指令代，受阻为空
}

// ApplyDateSwitch 成功即切代并进已落实；业务冲突只写受阻，不当作设施错误。
func ApplyDateSwitch(ctx context.Context, tx *ent.Tx, q DateApply) (DateApplyResult, error) {
	if tx == nil || !q.Scope.valid() || q.From == "" || q.Switch.Tenant != q.Scope.Tenant || q.Switch.Book != q.Scope.Book {
		return DateApplyResult{}, flow.ErrInvalid
	}
	row, err := SwitchInstruction(ctx, tx, q.Switch)
	// 切代成功后才推进到已落实。
	if err == nil {
		return q.stage(ctx, tx, DateApproved, row)
	}
	// 只有业务冲突转成受阻，设施错误必须整笔回滚。
	if !errors.Is(err, flow.ErrConflict) {
		return DateApplyResult{}, err
	}
	return q.stage(ctx, tx, DateBlocked, nil)
}

// stage 按当前阶段条件更新原单，旧页不能覆盖已推进的办理。
func (q DateApply) stage(ctx context.Context, tx *ent.Tx, to string, row *ent.HcmPerInstruction) (DateApplyResult, error) {
	if _, err := SetDateStage(ctx, tx, q.Scope, dateStageChange{From: q.From, To: to}); err != nil {
		return DateApplyResult{}, err
	}
	return DateApplyResult{Stage: to, Instruction: row}, nil
}
