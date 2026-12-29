// 本人入口只接受专用会话，不以员工或账套参数切换身份。
package service

import (
	"context"
	"go-wind-admin/app/admin/service/internal/directory"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntrySessions 由既有 identity.Manager 实现，每个动作重新验会话。
type EntrySessions interface {
	// EntrySession 按当前令牌和单据限制本人入口。
	EntrySession(context.Context, string, int64, string) (identity.EntryScope, error)
}

// SelfPort 与上游命令、资料密封及原件用途核对共用同一事务。
type SelfPort interface {
	// LoadSelf 状态只读进度，其他动作以 data.LoadEntryForm 复验并读取本单字段和任职依据。
	LoadSelf(context.Context, *ent.Tx, identity.EntryScope, string) (EntryFacts, error)
	// CheckFiles 经原附件服务复核当前原件版本、归属、用途和期限。
	CheckFiles(context.Context, *ent.Tx, identity.EntryScope, map[string]string) (EntryPhotos, error)
	// RecordSelf 仅密封变更项并写本版证据，再调用 data.SaveEntryForm。
	RecordSelf(context.Context, *ent.Tx, identity.EntryScope, EntryEdit) error
}

// SelfService 只在原命令事务下使用。
type SelfService struct {
	Session EntrySessions // 专用登录核查
	Port    SelfPort      // 受控读写和附件归属
	Rules   ProfileRules  // 已核属地及证件类型
}

// EntryFacts 仅由本单服务在锁内装配，绝不整包返回。
type EntryFacts struct {
	Page           directory.EntryPage // 本人获权办理记录与名称
	Reopened       bool                // 未变受控重开，仍标明本人来源
	Reauthenticate bool                // 旧代次不得继续读取详情。
	ArrivalState   string              // 由状态端核准的实际报到事实，缺失不推断已到
	CanRespond     bool                // 本人仍具备确认和报错资格
	AnswerState    string              // 待核实、待认可或须重开
	Form           data.EntryForm      // 允许项与资料版本
	Plan           perstore.EntryPlan  // 其他公司在职时只读共用资料
	Values         map[string]string   `json:"-"` // 本人现值和可用材料票据
	Reasons        map[int64]string    `json:"-"` // 受控解封的本人逐项原因
	Offer          per.EntryOffer      `json:"-"` // 核准用工安排
	Region         string              // 手机属地
	PreviousStart  string              // 改期前日期
	Staff          string              // 已办理实发工号
	Proxy          ProxyReason         `json:"-"` // 当前代录原因
	ProxyStarted   bool                // 本修订已有代录证据
}

// SelfInput 已核当前页面的变更和真实性勾选。
type SelfInput struct {
	Token   string            `json:"-"` // 当前会话
	Target  data.FormTarget   // 预期原单版本
	Action  string            // 保存、提交或补交
	Request string            // 请求号
	Mask    []string          // 最小变更集合
	Values  map[string]string `json:"-"` // 仅掩码内的值
	Confirm map[string]int64  // 本人重认版本
	Truth   bool              // 声明真实
}

// EntryEdit 供同一事务按变更项密封并记录本版证据，不含令牌。
type EntryEdit struct {
	Target  data.FormTarget   // 持有版本
	Request string            // 同一命令
	Mask    []string          // 变更项
	Values  map[string]string `json:"-"` // 合并、校验后的本单资料
	Confirm map[string]int64  // 只读认可项
	Submit  bool              // 同步记录真实性并提交
}

// load 每次变更也必须核实原单，与普通员工菜单权限隔离。
func (s SelfService) load(ctx context.Context, tx *ent.Tx, q SelfInput) (identity.EntryScope, EntryFacts, error) {
	if q.Token == "" {
		return identity.EntryScope{}, EntryFacts{}, identity.ErrUnauthenticated
	}
	if s.Session == nil || s.Port == nil || tx == nil || q.Target.Case <= 0 {
		return identity.EntryScope{}, EntryFacts{}, identity.ErrEntryHidden
	}
	scope, err := s.Session.EntrySession(ctx, q.Token, q.Target.Case, q.Action)
	if err != nil {
		return identity.EntryScope{}, EntryFacts{}, err
	}
	if scope.Case != q.Target.Case || scope.Access <= 0 || scope.Binding <= 0 || scope.Version <= 0 {
		return identity.EntryScope{}, EntryFacts{}, identity.ErrEntryHidden
	}
	return s.snapshot(ctx, tx, scope, q.Action)
}

// snapshot 以核准的身份定位资料，不接受跨单结果。
func (s SelfService) snapshot(ctx context.Context, tx *ent.Tx, scope identity.EntryScope, action string) (identity.EntryScope, EntryFacts, error) {
	f, err := s.Port.LoadSelf(ctx, tx, scope, action)
	if err != nil {
		return identity.EntryScope{}, EntryFacts{}, err
	}
	if scope.Case != f.Form.Target.Case {
		return identity.EntryScope{}, EntryFacts{}, identity.ErrEntryHidden
	}
	return scope, f, nil
}

// Change 填到一半可以保存，不按入职日期自动改变步骤。
func (s SelfService) Change(ctx context.Context, tx *ent.Tx, q SelfInput) error {
	_, err := personnelAction(ctx, func(ctx context.Context) (bool, error) {
		if !q.valid() || s.Rules == nil {
			return false, roles.ErrInvalid
		}
		scope, f, err := s.load(ctx, tx, q)
		if err != nil {
			return false, err
		}
		// 先确认本人写权限再处理原值。
		edit, err := f.prepare(q, s.Rules)
		if err != nil {
			return false, err
		}
		return s.record(ctx, tx, scope, edit)
	})
	return err
}

// record 已提供的照片仍须复核本单用途。
func (s SelfService) record(ctx context.Context, tx *ent.Tx, scope identity.EntryScope, edit EntryEdit) (bool, error) {
	files, err := s.Port.CheckFiles(ctx, tx, scope, edit.Values)
	if err != nil {
		return false, err
	}
	if err = edit.verify(files); err != nil {
		return false, err
	}
	return true, s.Port.RecordSelf(ctx, tx, scope, edit)
}

// valid 保存不能夹带提交，同次提交可沿用刚才保存的完整值。
func (q SelfInput) valid() bool {
	if !entryRequest.MatchString(q.Request) || len(q.Mask) != len(q.Values) {
		return false
	}
	if q.Action == "SAVE" {
		return !q.Truth && len(q.Confirm) == 0 && len(q.Mask) > 0
	}
	return q.Truth && (q.Action == "SUBMIT" || q.Action == "SUPPLEMENT")
}
