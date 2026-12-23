// 名册卡尾只读取独立签认的预掩码记录，不接触密文、密钥或卡号原值。
package perstore

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// RosterCard 是签认记录中的受控字段，密文摘要仅供核对且不对外返回。
type RosterCard struct {
	Book       string `json:"bookId"`     // 当前账套的十进制标识
	Store      string `json:"store"`      // 独立签认的门店键
	Person     string `json:"personId"`   // 稳定人员主键的十进制标识
	SecretRef  string `json:"secretRef"`  // 外部受控密文的摘要
	KeyVersion string `json:"keyVersion"` // 外部受控密钥版本
	Tail       string `json:"tail"`       // 独立签认的四位预掩码尾号
}

// rosterCardDigest 和 rosterCardTail 限定摘要与尾号的唯一合法文本格式。
var (
	rosterCardDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)
	rosterCardTail   = regexp.MustCompile(`^[0-9]{4}$`)
)

// RosterCard 按当前业务日读取唯一有效政策，并复用统一摘要和批准引用核验。
func (q Lookup) RosterCard(ctx context.Context, db *ent.Client, personID int64) (RosterCard, error) {
	var card RosterCard
	row, err := q.policy(ctx, db, "APPROVAL", fmt.Sprintf("card-%d-%d", q.Book, personID))
	// 尚未签认不属于异常，详情继续按原字段返回。
	if errors.Is(err, roles.ErrNotFound) {
		return card, nil
	}
	if err != nil {
		return card, err
	}
	// 字段集合和字段类型异常时封闭失败。
	if decode(row.Spec, &card) != nil {
		return RosterCard{}, roles.ErrConflict
	}
	// 账套或人员范围不符的记录不能用于本次详情。
	if card.Book != fmt.Sprint(q.Book) || card.Person != fmt.Sprint(personID) {
		return RosterCard{}, nil
	}
	return card, nil
}

// MaskedTail 只有同范围记录进入投影前才核验受控文本并生成掩码。
func (c RosterCard) MaskedTail() (string, error) {
	if !keys(c.KeyVersion) || !rosterCardDigest.MatchString(c.SecretRef) || !rosterCardTail.MatchString(c.Tail) {
		return "", roles.ErrConflict
	}
	return "****" + c.Tail, nil
}
