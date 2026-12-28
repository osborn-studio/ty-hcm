// 原单下载限于同一公司和工作获权的独立副本，下载时仍需重新取得 0021 的当前许可。
package directory

import (
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// fileCategory 按已核字段区分证件和银行卡，文件名和显示引用不参与识别。
func (c DetailCopy) fileCategory() bool {
	if !(per.OriginalSet{Files: []per.Original{c.File}}).Valid("DETAIL") {
		return false
	}
	if c.File.Category == "BANK_CARD" {
		return c.Key == "bank.photo"
	}
	return c.Key == "identity.photo"
}

// opposite 复用原件清单对正反面、不同文件和独立密文的成对校验，详情授权仍按单件取得。
func (c DetailCopy) opposite(other DetailCopy) bool {
	if c.Key != "identity.photo" || other.Key != c.Key || c.Source != other.Source || c.Current != other.Current {
		return false
	}
	// 现值必须同一期，历史件必须有同一原单修订。
	if c.Current && (c.From != other.From || c.Until != other.Until) || !c.Current && !c.Source.valid() {
		return false
	}
	pair := per.OriginalSet{Document: "身份证", Files: []per.Original{c.File, other.File}}
	return pair.Valid("APPROVAL")
}

// collectFiles 只保留原单页审核过的定位。不从当期资料补缺或从展示文字解析密文。
func (v *DetailView) collectFiles(b DetailBasis) error {
	if !b.Target.Source.valid() {
		return nil
	}
	v.files = map[int64]per.Original{}
	for _, c := range b.Copies {
		if c.File == (per.Original{}) {
			continue
		}
		if _, ok := c.displayFor(b); !ok {
			continue
		}
		// 受控原件只允许一种确定的用途和版本。
		if _, ok := v.files[c.File.ID]; ok {
			return roles.ErrConflict
		}
		v.files[c.File.ID] = c.File
	}
	return nil
}

// OriginalFile 只允许非审批的原单查阅，旧工作、现卡和其他修订都不能替换。
func (v DetailView) OriginalFile(q per.ViewRequest) (per.Original, error) {
	r, t := q.Route, v.request.Target
	file, ok := v.files[q.Asset]
	if !ok || !q.Valid() || r.Purpose != "DETAIL" || r.Case != t.Source.Case || r.Revision != t.Source.Revision || file.Edition != q.Edition {
		return per.Original{}, roles.ErrNotFound
	}
	return file, nil
}
