// 重开只允许按原单及结束版本取回同一关联，新单核权、开户与建单交原事务。
package service

import (
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReissueKey 不以请求号、操作人或新单日期区分重复重开。
type ReissueKey struct {
	Tenant     int64 // 企业
	Book       int64 // 原办理账套
	Case       int64 // 原单号
	EndVersion int64 // 已结束版本
}

// ReissueReceipt 只认原单事务形成的唯一关联。
type ReissueReceipt struct {
	Key     ReissueKey // 原单结束版本
	NewCase int64      // 新单号
}

// ReissueItem 旧资料及当前共用资料分别核用途，禁止传递旧核验结论。
type ReissueItem struct {
	Field    string    // 资料项或安排
	Ref      int64     // 受控引用
	Version  int64     // 资料版
	Until    time.Time // 首个不可再用的时刻
	Readable bool      // 具备原用途的读取权
	Reusable bool      // 新单用途已经核准
	Current  bool      // 本人现行共用资料
}

// ReissueScope 仅供锁内读取，旧记录保留原期限和原状态。
type ReissueScope struct {
	Source        ArrivalCase     // 原单
	Grant         ArrivalGrant    // 本店入职办理身份
	Linked        *ReissueReceipt // 已有新单
	NoEmployment  bool            // 核清原单未生效且没有其他办理在途
	NumberReady   bool            // 核准可发号或有本人原号
	WasShared     bool            // 原来还有工作
	Shared        bool            // 目前仍有工作
	Reconfirm     bool            // 适用规则或现值变化须重新确认
	Copies        []ReissueItem   // 合法副本和现值候选
	ActualAllowed bool            // 按原真实日已具备办理条件
	Resolved      bool            // 已查清原报到及结算范围
	Unsettled     []int64         // 仅未结事项
}

// ReissuePlan 新单始终重新核验、查重和审批，不带原单确认和查验。
type ReissuePlan struct {
	Key       ReissueKey       // 唯一关联
	Content   data.FormContent // 当前允许采用的资料
	Stage     string           // 待填写或待核验
	ReadOnly  bool             // 现有工作只读
	Day       string           // 必须核实的办理日期
	Episode   string           // 同一次真实报到
	Unsettled []int64          // 允许继续跟进的未结事项
}

// ReissuePort 由命令端持有企业锁，重放也要重验新旧范围。
type ReissuePort interface {
	// LockReissue 按旧单结束版本查询，读取当前有权可见的已有结果。
	LockReissue(context.Context, *ent.Tx, ReissueKey) (ReissueScope, error)
	// CreateOnce 新登记、账号及关联在原锁内原子创建，冲突时仅返回已提交的同键结果。
	CreateOnce(context.Context, *ent.Tx, ReissuePlan) (ReissueReceipt, error)
}

// ReissueService 只负责重开判定与调用唯一受理接口。
type ReissueService struct {
	Port ReissuePort // 原命令事务
}

// Key 始终取原单结束版，不能用新操作人的请求号另起一张。
func (s ReissueScope) Key() ReissueKey {
	k := s.Source.Key
	return ReissueKey{Tenant: k.Scope.Tenant, Book: k.Scope.Book, Case: k.Case, EndVersion: s.Source.Version}
}

// Reopen 先核权再复用已有新单，不再复制资料或重起期限。
func (s ReissueService) Reopen(ctx context.Context, tx *ent.Tx, key ReissueKey) (int64, error) {
	return personnelAction(ctx, func(ctx context.Context) (int64, error) {
		if tx == nil || s.Port == nil || key.Case <= 0 || key.Tenant <= 0 || key.Book <= 0 || key.EndVersion <= 0 {
			return 0, roles.ErrInvalid
		}
		f, err := s.Port.LockReissue(ctx, tx, key)
		if err != nil {
			return 0, err
		}
		if f.Key() != key || !f.authorized() {
			return 0, roles.ErrForbidden
		}
		// 已有新单时不再因旧材料到期重新建单。
		if f.Linked != nil {
			return f.Linked.result(key)
		}
		return s.create(ctx, tx, f)
	})
}

// create 必须先查明原单确有重开资格，再交给同一命令事务。
func (s ReissueService) create(ctx context.Context, tx *ent.Tx, f ReissueScope) (int64, error) {
	plan, err := f.Plan()
	if err != nil {
		return 0, err
	}
	row, err := s.Port.CreateOnce(ctx, tx, plan)
	if err != nil {
		return 0, err
	}
	return row.result(f.Key())
}

// result 不准将原单恢复，也不返回其他原单的结果。
func (r ReissueReceipt) result(key ReissueKey) (int64, error) {
	if r.Key != key || r.NewCase <= 0 || r.NewCase == key.Case {
		return 0, roles.ErrConflict
	}
	return r.NewCase, nil
}

// authorized 送审前取消的单没有执行指令，仍须核实原单与当前人员及授权。
func (s ReissueScope) authorized() bool {
	v, g := s.Source, s.Grant
	if g.Role != "HR" || !g.Actor.Handle || v.Review.Stage != "CANCELLED" || v.Change != "NONE" || !v.inScope(g) {
		return false
	}
	if v.Execution == "NONE" {
		return !v.Approved && v.Key.Execution == 0 && v.Key.Generation == 0
	}
	return v.Execution == "TERMINATED" && v.Key.valid()
}

// Plan 先核结算及真实日期，再重建当前范围允许的新单副本。
func (s ReissueScope) Plan() (ReissuePlan, error) {
	if !s.authorized() || !s.NoEmployment || !s.NumberReady || s.Linked != nil || s.Source.Now.IsZero() {
		return ReissuePlan{}, roles.ErrConflict
	}
	p := ReissuePlan{Key: s.Key(), Day: s.Source.Key.Day}
	v := s.Source
	if !v.noVisit() {
		if !s.ActualAllowed || !s.Resolved || !v.verifiedVisit() {
			return ReissuePlan{}, roles.ErrConflict
		}
		p.Day, p.Episode, p.Unsettled = v.Fact.Actual, v.Fact.Episode, slices.Clone(s.Unsettled)
	}
	// 未获准采用的原件一律留空，不借重开恢复清除过的资料。
	if err := s.selectCopies(&p); err != nil {
		return ReissuePlan{}, err
	}
	return p, nil
}

// selectCopies 不接收后台资料、核验结果和旧确认，缺任何必交项均回填写。
func (s ReissueScope) selectCopies(p *ReissuePlan) error {
	p.Content.Fields = map[string]data.FormValue{}
	for _, item := range s.Copies {
		if !s.usable(item) {
			continue
		}
		if err := p.copyItem(item); err != nil {
			return err
		}
	}
	if p.Content.Offer == 0 {
		return roles.ErrConflict
	}
	return s.checkProfile(p)
}

// checkProfile 按原有跨公司规则处理缺项和最后一份工作的结束。
func (s ReissueScope) checkProfile(p *ReissuePlan) error {
	profile := perstore.EntryProfile{WasShared: s.WasShared, Shared: s.Shared, Stage: "REOPEN"}
	for key, bit := range entryProfileKeys {
		if p.Content.Fields[key].Ref == 0 {
			profile.Missing |= bit
		}
	}
	plan := profile.Reconcile()
	// 号码等共用值缺失时必须先回详情补核。
	if plan.Stage != "VERIFY" && plan.Stage != "FILL" {
		return roles.ErrConflict
	}
	p.Stage, p.ReadOnly = plan.Stage, plan.ReadOnly
	if p.Stage == "VERIFY" && (s.Reconfirm || s.Shared != s.WasShared) {
		p.Stage = "FILL"
	}
	return nil
}

// usable 共用资料只取新现值，最后一份工作截止时不能沿用旧证卡照片。
func (s ReissueScope) usable(item ReissueItem) bool {
	if !item.Readable || !item.Reusable || !s.Source.Now.Before(item.Until) || item.Ref <= 0 || item.Version <= 0 {
		return false
	}
	bit := entryProfileKeys[item.Field]
	if bit == 0 {
		return !item.Current && (item.Field == "offer" || item.Field == "registration" || item.Field == "materials")
	}
	if s.WasShared && !s.Shared && (bit == perstore.IDPhoto || bit == perstore.CardPhoto) {
		return false
	}
	return item.Current == s.Shared
}

// copyItem 只采用单一版本，冲突必须先核实。
func (p *ReissuePlan) copyItem(item ReissueItem) error {
	if item.Field == "offer" {
		if p.Content.Offer != 0 {
			return roles.ErrConflict
		}
		p.Content.Offer = item.Ref
		return nil
	}
	if _, ok := p.Content.Fields[item.Field]; ok {
		return roles.ErrConflict
	}
	// 原引用来源只反映沿用与共用，不能携带原代录的签名。
	source := "COPY"
	if item.Current {
		source = "SHARED"
	}
	p.Content.Fields[item.Field] = data.FormValue{Ref: item.Ref, Edition: item.Version, Source: source}
	return nil
}
