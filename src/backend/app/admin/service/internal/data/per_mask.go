// 默认只交出遮住后的样子。完整号码在本层算出后四位后立即清除，不外传，也不算一次查看。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// maskLimit 号码至少有这么多位才给后四位，再短就整项遮住。
const maskLimit = 8

// DailyMask 一项资料遮住后可以显示的内容。
type DailyMask struct {
	Found bool   // 有内容可以点「查看」
	Tail  string // 号码后四位，不足八位时为空
	Bank  string // 工资卡开户行，只有读取工资卡时才有
}

// storedCard 整卡密文的内容，两项缺一不可。
type storedCard struct {
	Name   string `json:"name"`   // 开户行
	Number string `json:"number"` // 完整卡号
}

// maskTail 取号码后四位，不足八位时不给任何数字。
func maskTail(number string) string {
	digits := []rune(number)
	if len(digits) < maskLimit {
		return ""
	}
	return string(digits[len(digits)-4:])
}

// openCard 受损的整卡不能当作未登记。
func openCard(raw []byte) (storedCard, error) {
	var card storedCard
	if json.Unmarshal(raw, &card) != nil || card.Name == "" || card.Number == "" {
		return storedCard{}, roles.ErrConflict
	}
	return card, nil
}

// DailyMask 按本工作的现行资料算出遮住后的样子，field 只用 ID 或 CARD，不写查看记录。
func (r SecretRepo) DailyMask(ctx context.Context, tx *ent.Tx, j *ent.HcmPerEmployment, field string) (DailyMask, error) {
	if r.Keys == nil || j == nil || int64(r.Session.TenantID) != j.TenantID || r.Session.UserID == 0 {
		return DailyMask{}, roles.ErrForbidden
	}
	d, use, err := r.dailyProfile(ctx, tx, j, field)
	if err != nil || d.row == nil {
		return DailyMask{}, err
	}
	// 用途已到期就点不开「查看」，也不提示有内容。
	if !usable(use) {
		return DailyMask{}, roles.ErrForbidden
	}
	return r.maskRow(d.row, field)
}

// maskRow 打开一份密文，只带出后四位和开户行，完整内容随即清除。
func (r SecretRepo) maskRow(row *ent.HcmPerSecret, field string) (DailyMask, error) {
	raw, err := r.Keys.verify(row)
	defer clear(raw)
	if err != nil {
		return DailyMask{}, errSecretFault
	}
	if field != "CARD" {
		return DailyMask{Found: len(raw) > 0, Tail: maskTail(string(raw))}, nil
	}
	card, err := openCard(raw)
	return DailyMask{Found: err == nil, Tail: maskTail(card.Number), Bank: card.Name}, err
}

// MaskedValues 回看入职单时只交出号码后四位，开户行和证件类型照旧给出。返回值依次为可直接显示的内容和遮住项。
func (u EntryUnseal) MaskedValues(ctx context.Context, tx *ent.Tx, q EntryUnsealQuery, binding int64) (map[string]string, map[string]string, error) {
	if len(q.Allowed) == 0 {
		return nil, nil, nil
	}
	values, err := u.CurrentValues(ctx, tx, q)
	if err != nil {
		return nil, nil, err
	}
	masks := hideNumbers(values)
	// 只看到后四位不算查看，证件号和工资卡的记录等点「查看」时再写。
	ids := q.reviewIDs(values)
	for id, item := range ids {
		if item == "ID" || item == "CARD" {
			delete(ids, id)
		}
	}
	err = q.logReview(ctx, tx, ids, reviewReader{int64(u.Store.Session.UserID), binding})
	return values, masks, err
}

// hideNumbers 从可显示的内容里拿掉完整号码，改成后四位另行交出。
func hideNumbers(values map[string]string) map[string]string {
	masks := map[string]string{}
	for _, key := range []string{"identity.number", "bank.number"} {
		if values[key] != "" {
			masks[key] = maskTail(values[key])
		}
		delete(values, key)
	}
	return masks
}
