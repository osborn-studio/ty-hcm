// 名单行与在册现值使用同一等值引用，不把原文或旧值写进计划。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// profileRefs 为一行启用名单生成与现值可比的四类资料引用。
func (x *openingSession) profileRefs() (perstore.OpeningProfile, error) {
	v, keys := x.row.Values, x.vault.Keys
	name, err := data.OpeningProfileRef(keys, "NAME", []byte(v["姓名"]))
	if err != nil {
		return perstore.OpeningProfile{}, roles.ErrConflict
	}
	phone, err := data.OpeningProfileRef(keys, "PHONE", []byte(v["手机号"]))
	if err != nil {
		return perstore.OpeningProfile{}, roles.ErrConflict
	}
	doc, err := keys.DocumentMarker(openingDocument(v["证件类型"]), []byte(v["证件号码"]))
	if err != nil {
		return perstore.OpeningProfile{}, roles.ErrConflict
	}
	card, err := data.OpeningCardRef(keys, v["开户银行"], v["银行卡号"])
	if err != nil {
		return perstore.OpeningProfile{}, roles.ErrConflict
	}
	return perstore.OpeningProfile{Name: name, Phone: phone, Document: doc, Card: card}, nil
}

// payRef 为一行启用名单生成与现行待遇可比的引用。
func (x *openingSession) payRef() (string, error) {
	d := x.duty
	if d == nil || d.Payroll == nil {
		return "", roles.ErrConflict
	}
	v := x.row.Values
	terms := data.OpeningPayTerms{Group: v["工资组"], Currency: d.Currency, Unit: d.Unit, Policy: d.Payroll.ID, Amount: v["工资金额"]}
	ref, err := data.OpeningPayRef(x.vault.Keys, terms)
	if err != nil {
		return "", roles.ErrConflict
	}
	return ref, nil
}
