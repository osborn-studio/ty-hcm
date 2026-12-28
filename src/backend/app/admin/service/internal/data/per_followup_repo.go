// 逐日事项的原始来源和核准凭据由调用方在企业锁内还原，不接收界面自编业务键。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// FollowupOwner 记录登记时责任人的成员、绑定和自然人，不依赖会变化的当前会话。
type FollowupOwner struct {
	Member  int64  // 责任成员
	Binding int64  // 当时有效绑定
	Key     string // 当时自然人键
}

// valid 责任人身份三项必须同时具备。
func (o FollowupOwner) valid() bool {
	return o.Member > 0 && o.Binding > 0 && per.TermReference(o.Key)
}

// FollowupActor 通过上层同账、同人和授权核验后的受理身份。
type FollowupActor struct {
	Member  int64  // 经办成员
	Binding int64  // 当前核准绑定
	Key     string // 实际自然人
	Command int64  // 受理命令
}

// FollowupRequest 同一明细的连续一组日期，按来源归属决定报到或工作投递。
type FollowupRequest struct {
	Legacy       map[string]LegacyCoverage // 锁内核过的旧月件逐日覆盖
	Source       perstore.FollowupSource   // 首次来源和稳定事项
	BookID       int64                     // 本次真实账套
	CaseID       int64                     // 本次原单
	RevisionID   int64                     // 本次采用的修订
	Company      string                    // 公司
	Subject      string                    // 已按归属核验的稳定对象
	EmploymentID int64                     // 工作未建时留空
	ArrivalID    int64                     // 报到来源
	OwnerMember  int64                     // 交接责任人
	OwnerBinding int64                     // 登记时责任人绑定
	OwnerKey     string                    // 登记时责任人自然人
	Period       orgfacts.Period           // 当地核实覆盖
	Zone         string                    // 公司核准时区
	Proof        string                    // 未结事项或差额的受控依据
	Target       string                    // 受控接收方，空值为人工跟进
	Actor        FollowupActor             // 当前核实人
	At           time.Time                 // 本次核实时刻
	Change       *FollowupChange           // 对单日原件的核准更正
	Resume       bool                      // 建工作后承接同一次报到的未结事项
}

// valid 校验命令、经办人及稳定键，不能以空原单办理。
func (a FollowupActor) valid() bool {
	return a.Member > 0 && a.Binding > 0 && a.Command > 0 && per.TermReference(a.Key)
}

// valid 首次来源必须是报到或真实工作，类别由原始事项确定。
func (q FollowupRequest) valid() bool {
	if q.BookID < 1 || q.CaseID < 1 || q.RevisionID < 1 || q.OwnerMember < 1 || !q.Actor.valid() || q.At.IsZero() {
		return false
	}
	if q.ArrivalID < 0 || q.EmploymentID < 0 || q.ArrivalID == 0 && q.EmploymentID == 0 {
		return false
	}
	// 只使用受控标识，不允许把金额或说明当成指令。
	if !perstore.FollowupRef(q.Proof) || q.Target != "" && !perstore.FollowupRef(q.Target) {
		return false
	}
	return validFollowupKey(q.Subject) && validFollowupKey(q.Company) && q.validKind()
}

// validFollowupKey 不静默纠正原始标识。
func validFollowupKey(key string) bool {
	v, err := per.BusinessKey(key)
	return err == nil && v == key
}

// routing 无需下游确认的事项不建立交接行。
func (q FollowupRequest) routing() string {
	if q.Target == "" {
		return "MANUAL"
	}
	if q.EmploymentID > 0 {
		return "WORK"
	}
	return "ARRIVAL"
}

// RegisterFollowups 批量核对后写入，调用方遇错整体回滚，提交前禁止外发。
func RegisterFollowups(ctx context.Context, tx *ent.Tx, q FollowupRequest) ([]int64, error) {
	if !q.valid() {
		return nil, roles.ErrInvalid
	}
	days, err := q.Source.Days(q.Period, q.Zone)
	if err != nil {
		return nil, err
	}
	// 同一企业共用明细，不能因换单或跨月再次领取。
	if err = lockStaffTenant(ctx, tx, q.Source.TenantID); err != nil {
		return nil, err
	}
	// 责任人的当时绑定和自然人随登记证据固化，后续换绑不能接管旧事项。
	q, err = q.resolveOwner(ctx, tx)
	if err != nil {
		return nil, err
	}
	return q.register(ctx, tx, days)
}

// resolveOwner 补齐并核对登记时责任人的成员、绑定和自然人。
func (q FollowupRequest) resolveOwner(ctx context.Context, tx *ent.Tx) (FollowupRequest, error) {
	// 显式提供的身份先校验绑定和成员归属。
	if q.OwnerBinding > 0 || q.OwnerKey != "" {
		if err := q.verifyOwner(ctx, tx, FollowupOwner{Member: q.OwnerMember, Binding: q.OwnerBinding, Key: q.OwnerKey}); err != nil {
			return q, err
		}
		return q, nil
	}
	// 规格未单列责任人时，仅在当前办理人就是责任人的旧调用中使用其可信身份。
	if q.OwnerMember == q.Actor.Member {
		q.OwnerBinding, q.OwnerKey = q.Actor.Binding, q.Actor.Key
		return q, nil
	}
	// 否则按责任人成员当前有效绑定补齐。
	member, err := tx.Membership.Query().Where(membership.TenantID(uint32(q.Source.TenantID)), membership.ID(uint32(q.OwnerMember)), membership.DeletedAtIsNil()).Only(ctx)
	if err != nil {
		return q, roles.ErrInvalid
	}
	row, err := tx.HcmPersonBinding.Query().Where(binding.UserID(int64(*member.UserID)), binding.EndedAtIsNil()).Order(ent.Asc(binding.FieldID)).Only(ctx)
	if err != nil {
		return q, roles.ErrInvalid
	}
	q.OwnerBinding, q.OwnerKey = row.ID, row.PersonKey
	return q, q.verifyOwner(ctx, tx, FollowupOwner{Member: q.OwnerMember, Binding: q.OwnerBinding, Key: q.OwnerKey})
}

// verifyOwner 绑定、自然人和成员必须一一对应，禁止借用他人的登记身份。
func (q FollowupRequest) verifyOwner(ctx context.Context, tx *ent.Tx, owner FollowupOwner) error {
	if !owner.valid() {
		return roles.ErrInvalid
	}
	row, err := tx.HcmPersonBinding.Query().Where(binding.ID(owner.Binding), binding.PersonKey(owner.Key), binding.EndedAtIsNil()).Only(ctx)
	if err != nil {
		return roles.ErrInvalid
	}
	member, err := tx.Membership.Query().Where(membership.TenantID(uint32(q.Source.TenantID)), membership.ID(uint32(owner.Member)), membership.DeletedAtIsNil()).Only(ctx)
	if err != nil || int64(*member.UserID) != row.UserID {
		return roles.ErrInvalid
	}
	return nil
}

// register 同一事务内批量核对全部受影响日。
func (q FollowupRequest) register(ctx context.Context, tx *ent.Tx, days []perstore.FollowupDay) ([]int64, error) {
	if err := q.verifyWork(ctx, tx); err != nil {
		return nil, err
	}
	history, err := q.readLedger(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err = q.checkLegacy(ctx, tx, days); err != nil {
		return nil, err
	}
	// 所有来源一致后才写入新增或更正的日期。
	plan, err := q.plan(days, history)
	if err != nil {
		return nil, err
	}
	return plan.saveInOrder(ctx, tx)
}

// loadHistory 按最初来源而非后继修订回查全部版。
func (q FollowupRequest) loadHistory(ctx context.Context, tx *ent.Tx) ([]*ent.HcmPerFollowup, error) {
	s := q.Source
	return tx.HcmPerFollowup.Query().Where(hcmperfollowup.TenantID(s.TenantID), hcmperfollowup.EpisodeKey(s.Episode),
		hcmperfollowup.Kind(s.Kind), hcmperfollowup.OriginLineKey(s.Origin)).Order(ent.Asc(hcmperfollowup.FieldEdition)).ForUpdate().All(ctx)
}

// followupBatch 返回顺序始终与当地日期一致，重放仅填原行号。
type followupBatch struct {
	request FollowupRequest  // 已核单据
	ids     []int64          // 按日期对应的持久行号
	fresh   []*dailyFollowup // 新增行
}

// dailyFollowup 仅保存事务内预分配行号和关联键。
type dailyFollowup struct {
	day      perstore.FollowupDay // 业务日或无期间项
	prior    *ent.HcmPerFollowup  // 当前明细前件
	previous int64                // 最近已确认的同账同工作交接
	pos      int                  // 原日期顺序
	id       int64                // 本版跟进号
	handoff  int64                // 真实工作交接
	source   string               // 稳定来源号
	key      string               // 投递指令
}

// followupPeriod 日期只按当地年月日比较。
func followupPeriod(f *ent.HcmPerFollowup) string {
	if f.FromDay == nil {
		return "NONE"
	}
	return f.FromDay.Format("D20060102")
}

// plan 预先核对每一日，未核清时整批不落库。
func (q FollowupRequest) plan(days []perstore.FollowupDay, h followupLedger) (followupBatch, error) {
	b := followupBatch{request: q}
	if q.Change != nil && (len(days) != 1 || q.Resume || !q.Change.valid(q)) {
		return b, roles.ErrInvalid
	}
	for _, day := range days {
		// 已结日不加入续办结果，重放或原指令待查返回已有行号。
		next, existing, err := q.nextDay(day, h)
		if err != nil {
			return followupBatch{}, err
		}
		b.appendDay(next, existing)
	}
	return b, nil
}

// sameItem 再次受理不得换对象、工作或核实依据。
func (q FollowupRequest) sameItem(f *ent.HcmPerFollowup) bool {
	return f.CompanyKey == q.Company && f.SubjectKey == q.Subject && f.BookID == q.BookID && f.CaseID == q.CaseID && f.RevisionID == q.RevisionID &&
		f.Routing == q.routing() && f.ProofRef == q.Proof && f.OwnerMember == q.OwnerMember &&
		followupID(f.EmploymentID) == q.EmploymentID && followupID(f.ArrivalID) == q.ArrivalID
}

// followupID 缺少可选外键时返回约定的零值。
func followupID(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

// appendDay 只返回未结的续办日，重放保留原顺序。
func (b *followupBatch) appendDay(next *dailyFollowup, existing int64) {
	if next != nil {
		next.pos = len(b.ids)
		b.fresh = append(b.fresh, next)
	}
	if next != nil || existing > 0 {
		b.ids = append(b.ids, existing)
	}
}
