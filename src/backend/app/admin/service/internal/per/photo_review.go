// 识别只提供比对提示，照片结果须与人工核实、适用日期和最新字段版一致。
package per

import (
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// EntryPhotoReview 从同一证件或银行卡的最新原件和人工核实证据重建。
type EntryPhotoReview struct {
	Kind           string // 证件或银行卡
	State          string // 原件比对提示
	Checked        bool   // 获权人员实际核过
	Foreign        bool   // 核实为他人原件
	OwnerConfirmed bool   // 无持卡人姓名时人工另核本人
	ReasonRef      int64  // 异常仍通过的说明
	Day            string // 本次入职日
	Expires        string // 证件所载最后有效日，长期为空
}

// Passed 改期按新日期再核，疑问必须有人工说明且不能推翻已知的归属冲突。
func (r EntryPhotoReview) Passed() bool {
	if _, err := parseDay(r.Day); err != nil || !r.Checked || r.Foreign || r.Kind != "ID" && r.Kind != "CARD" {
		return false
	}
	if r.Expires != "" {
		if _, err := parseDay(r.Expires); err != nil || r.Kind != "ID" || r.Expires < r.Day && r.ReasonRef <= 0 {
			return false
		}
	}
	// 无法识别仍可人工核实，无姓名卡还需单独确认持卡人。
	switch r.State {
	case "MATCH":
		return true
	case "DIFFERENT", "UNCLEAR", "UNAVAILABLE":
		return r.ReasonRef > 0
	case "NO_NAME":
		return r.Kind == "CARD" && r.ReasonRef > 0 && r.OwnerConfirmed
	}
	return false
}

// EntryImpact 字段或照片变化的重验范围，与单据其他项目独立。
type EntryImpact struct {
	Review            []string // 失效的相关核验项
	RecheckName       bool     // 同名及可信匹配须重查
	ResetConfirmation bool     // 本人和当面确认均失效
}

// ChangedFields 同卡、同证的输入与照片共用比对依据。姓名变化也影响持卡人。
func ChangedFields(fields []string) (EntryImpact, error) {
	if len(fields) == 0 || !validFields(fields) {
		return EntryImpact{}, orgfacts.ErrInvalid
	}
	impact := EntryImpact{ResetConfirmation: true, Review: slices.Clone(fields)}
	card, document := false, false
	for _, k := range fields {
		card = card || k == "name" || strings.HasPrefix(k, "bank.")
		document = document || strings.HasPrefix(k, "identity.")
	}
	// 无关字段保留当前核实，关联字段统一重新核对。
	impact.RecheckName = document || slices.Contains(fields, "name")
	if card {
		impact.Review = append(impact.Review, "bank.name", "bank.number", "bank.photo", "bank.holder")
	}
	if document {
		impact.Review = append(impact.Review, "identity.kind", "identity.number", "identity.photo")
	}
	slices.Sort(impact.Review)
	impact.Review = slices.Compact(impact.Review)
	return impact, nil
}
