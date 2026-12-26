// 共用资料只从员工详情办理，范围和版本从调用方事务取得。
package service

import (
	"context"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProfileContext 已核资料、在职范围与原提交人各自的权限依据。
type ProfileContext struct {
	Tenant         int64             // 资料企业
	Book           int64             // 原办理账套
	Revision       int64             // 对应审批修订
	Checks         IdentityChecks    // 证件与核名的锁内证据
	Subject        string            // 已核员工自然人
	Works          []int64           // 全部受影响的在职工作
	Aliases        map[string]string // 当前核准别名
	Submitter      per.ProfileGrant  // 经办人单次完整授权
	Basis          string            // 冻结公司、门店、工作截止的版本摘要
	Profile        string            // 原共用现值摘要
	EntrySubmitted bool              // 关联入职已送审
}

// ProfilePort 锁内读取与写入由同一事务承担，写入时一并保存版本、加密原因和审计。
type ProfilePort interface {
	// LockProfile 当前命令已绑定对象，重新核实本次范围和身份。
	LockProfile(context.Context, *ent.Tx, Correction) (ProfileContext, error)
	// SaveProfile 直改只写已密封的引用，需审批的修改只发起独立修订。
	SaveProfile(context.Context, *ent.Tx, ProfileWrite) error
}

// ProfileRules 使用属地的核准号码规则，未配置一律拒绝。
type ProfileRules interface {
	// PhoneAllowed 验证区号与本地号码。
	PhoneAllowed(region, local string) bool
	// DocumentAllowed 其他证件类型须由对应规则验证。
	DocumentAllowed(kind, number string) bool
}

// ProfileService 由发单调用方持有事务，禁止独立提交。
type ProfileService struct {
	Repo  ProfilePort  // 授权、密文与审计适配
	Rules ProfileRules // 地区及证件规则
}

// Correction 每次处理一个字段，不接受客户端传来的办理人或生效状态。
type Correction struct {
	Kind   string // 证件类型，仅证件更正可用
	Field  string // 共用字段
	Value  string `json:"-"` // 原始资料，禁止序列化
	Region string // 国家或地区区号
	Reason string `json:"-"` // 非空原因，仅入受控存储
}

// ProfileWrite 只在当前事务内传递，不能用作响应。
type ProfileWrite struct {
	Correction                // 已校验的资料
	Scope      ProfileContext // 刚核实的办理范围
	Decision   string         // 直接生效或提交另审
}

// Change 先核权限、完整在职范围和办理状态，再生成对应指令。
func (s ProfileService) Change(ctx context.Context, tx *ent.Tx, in Correction) error {
	_, err := personnelAction(ctx, func(ctx context.Context) (bool, error) {
		if tx == nil || s.Repo == nil || s.Rules == nil {
			return false, roles.ErrInvalid
		}
		k, err := s.Repo.LockProfile(ctx, tx, in)
		if err != nil {
			return false, err
		}
		// 授权及字段均满足后才可持久化。
		w, err := s.authorized(in, k)
		if err != nil {
			return false, err
		}
		return true, s.Repo.SaveProfile(ctx, tx, w)
	})
	return err
}

// authorized 拒绝本人、跨店拼接和在审覆盖。
func (s ProfileService) authorized(in Correction, k ProfileContext) (ProfileWrite, error) {
	if !k.allows(profileAction(in.Field)) {
		return ProfileWrite{}, roles.ErrForbidden
	}
	if k.EntrySubmitted {
		return ProfileWrite{}, roles.ErrConflict
	}
	if in.Field != "ID" && in.Kind != "" || in.Field != "PHONE" && in.Region != "" {
		return ProfileWrite{}, roles.ErrInvalid
	}
	return s.prepare(in, k)
}

// allows 未知归属或缺少冻结依据拒绝办理。
func (k ProfileContext) allows(action string) bool {
	return k.Basis != "" && k.Profile != "" && k.Submitter.Covers(action, k.Works) &&
		k.Submitter.Independent(k.Aliases, []string{k.Subject})
}

// profileAction 沿用字段授权的动作名，未知字段无法授权。
func profileAction(field string) string {
	switch field {
	case "PHONE":
		return "changePhone"
	case "NAME":
		return "requestName"
	case "ID":
		return "requestIdentity"
	}
	return ""
}

// prepare 修改原因必须随版本单独留痕。
func (s ProfileService) prepare(in Correction, k ProfileContext) (ProfileWrite, error) {
	reason, ok := per.ProfileText(in.Reason, 500)
	if !ok {
		return ProfileWrite{}, roles.ErrInvalid
	}
	w := ProfileWrite{Correction: in, Scope: k}
	w.Reason = reason
	// 只有手机号由获权 HR 直改，其他字段独立审批。
	if in.Field == "PHONE" {
		w.Decision = "APPLY"
		value, err := s.phone(in.Region, in.Value)
		w.Value = value
		return w, err
	}
	return s.identityCorrection(w)
}

// phone 保留国际区号和本地前零，长度包含区号，地区格式由权威规则再校验。
func (s ProfileService) phone(region, raw string) (string, error) {
	code := strings.TrimPrefix(region, "+")
	local := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(raw)
	n := len(code) + len(local)
	if n < 6 || n > 15 || !per.ProfileDigits(code) || !per.ProfileDigits(local) || !s.Rules.PhoneAllowed(code, local) {
		return "", roles.ErrInvalid
	}
	return "+" + code + local, nil
}
