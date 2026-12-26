// 一份工资卡在所有当前公司共用，提交和核对都复核同一版原件与经办授权。
package service

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"strings"
)

// CardChange 原值仅作为整卡密封输入，不单独换照片或持卡人。
type CardChange struct {
	Bank    string `json:"-"` // 开户银行
	Number  string `json:"-"` // 含前零的文本
	Holder  string `json:"-"` // 必须等于已核本人姓名
	Photo   int64  // 本次获准原件
	Edition int64  // 原件版本
	Reason  string `json:"-"` // 经办原因
}

// CardBasis 由上游在锁内读取工作、当前整卡和上传件。
type CardBasis struct {
	Scope   ProfileContext // 当前共用资料
	Name    string         `json:"-"` // 已核姓名
	Photo   int64          // 有权使用的照片
	Edition int64          // 原件版本
	Pending bool           // 已有在办核对
}

// CardPort 与既有上传、密文和独立核对修订的事务边界。
type CardPort interface {
	// LockCard 复核授权及照片用途，不能从请求接受新卡已核准。
	LockCard(context.Context, *ent.Tx, int64) (CardBasis, error)
	// SubmitCard 当前事务锁内密封整卡并建立唯一待核修订，不写现值。
	SubmitCard(context.Context, *ent.Tx, CardBasis, CardChange) error
}

// CardService 不持有上传或审批实现。
type CardService struct {
	Repo CardPort // 受控命令仓储
}

// Submit 在审批或核对期间拒绝另一申请。
func (s CardService) Submit(ctx context.Context, tx *ent.Tx, in CardChange) error {
	_, err := personnelAction(ctx, func(ctx context.Context) (bool, error) {
		if tx == nil || s.Repo == nil || in.Photo <= 0 || in.Edition <= 0 {
			return false, roles.ErrInvalid
		}
		k, err := s.Repo.LockCard(ctx, tx, in.Photo)
		if err != nil {
			return false, err
		}
		// 写入前核对整卡、本人和全部在职范围。
		normalized, err := k.normalize(in)
		if err != nil {
			return false, err
		}
		return true, s.Repo.SubmitCard(ctx, tx, k, normalized)
	})
	return err
}

// normalize 只去卡号中的普通空格，绝不转为数值。
func (k CardBasis) normalize(in CardChange) (CardChange, error) {
	if !k.Scope.allows("requestCard") {
		return CardChange{}, roles.ErrForbidden
	}
	if k.Pending || k.Scope.EntrySubmitted {
		return CardChange{}, roles.ErrConflict
	}
	return k.validateCard(in)
}

// validateCard 在核权和排他检查之后再处理个人资料。
func (k CardBasis) validateCard(in CardChange) (CardChange, error) {
	bank, b := per.ProfileText(in.Bank, 60)
	reason, r := per.ProfileText(in.Reason, 500)
	number := strings.ReplaceAll(in.Number, " ", "")
	if !b || !r || !per.ProfileDigits(number) || len(number) < 12 || len(number) > 19 {
		return CardChange{}, roles.ErrInvalid
	}
	// 客户端不得改人或偷换照片。
	if k.Name == "" || in.Holder != k.Name || in.Photo != k.Photo || in.Edition != k.Edition {
		return CardChange{}, roles.ErrConflict
	}
	in.Bank, in.Reason, in.Number = bank, reason, number
	return in, nil
}

// CardCheck 由核对任务提供已验证的组、实际原件查看证据和人工核对结果。
type CardCheck struct {
	Frozen         CardBasis        // 经办冻结版本
	Current        CardBasis        // 当前复核版本
	Checker        per.ProfileGrant // 实际核对身份
	PhotoViewed    bool             // 当前核对人完成本版查看
	Recognition    string           // 识别结论
	Explanation    string           `json:"-"` // 异常核实的受控说明
	OtherOwner     bool             // 确认非本人
	OwnerConfirmed bool             // 已经人工确认持卡人
}

// Next 先判申请是否失效，再判核对人能否接续；只失去核对资格须另派。
func (r CardCheck) Next() string {
	old, now := r.Frozen, r.Current
	if !old.Scope.unchanged(now.Scope, "requestCard") || old.Photo <= 0 || old.Edition <= 0 ||
		old.Photo != now.Photo || old.Edition != now.Edition || old.Name == "" || old.Name != now.Name {
		return "INVALID"
	}
	if !r.Checker.Covers("checkCard", now.Scope.Works) {
		return "REASSIGN"
	}
	// 未回避或未看原件不能留下结论。
	if !now.Scope.independent(r.Checker, "checkCard") || !r.PhotoViewed {
		return "DENY"
	}
	return r.verdict()
}

// verdict 人工结论优先，异人卡必须退回。
func (r CardCheck) verdict() string {
	if r.OtherOwner {
		return "RETURNED"
	}
	if !r.OwnerConfirmed || !r.explained() {
		return "SUPPLEMENT"
	}
	return "APPLY"
}

// explained 识别缺失或差异时必须人工核实并说明。
func (r CardCheck) explained() bool {
	switch r.Recognition {
	case "MATCH":
		return true
	case "DIFFERENCE", "BLURRED", "UNNAMED", "UNAVAILABLE":
		_, ok := per.ProfileText(r.Explanation, 500)
		return ok
	default:
		return false
	}
}
