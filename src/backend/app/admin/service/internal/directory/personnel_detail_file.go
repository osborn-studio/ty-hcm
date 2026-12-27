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

// collectFiles 只保留原单页审核过的定位。不从当期资料补缺或从展示文字解析密文。
func (v *DetailView) collectFiles(b DetailBasis) error {
	if !b.Target.Source.valid() {
		return nil
	}
	v.files = map[int64]per.Original{}
	for _, c := range b.Copies {
		if !c.matches(b) || !c.fileCategory() {
			continue
		}
		if _, ok := c.display(); !ok {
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
