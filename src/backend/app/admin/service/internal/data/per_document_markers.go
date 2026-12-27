// 兼容旧身份证尾位的小写标记，核对中不改写已采用的历史记录。
package data

import (
	"bytes"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// documentTags 主标记只取规范值，旧标记只供同一证件种类核对。
type documentTags struct {
	current  string // 规范号码的标记
	previous string // 历史小写尾位的标记
}

// documentTags 不改变调用方的原文。旧历史即使已清原件也只需按标记查重。
func (k *SecretKeys) documentTags(kind string, raw []byte) (documentTags, error) {
	actual, err := k.DocumentMarker(kind, raw)
	if err != nil || !per.ResidentLetter(kind, raw) {
		return documentTags{current: actual}, err
	}
	alternate := bytes.Clone(raw)
	defer clear(alternate)
	// 兼容历史大、小写，其他类型即使有相同字符也不能扩展匹配。
	alternate[17] = 'x'
	if raw[17] == 'x' {
		alternate[17] = 'X'
	}
	other, err := k.DocumentMarker(kind, alternate)
	if err != nil {
		return documentTags{}, err
	}
	if raw[17] == 'x' {
		return documentTags{current: other, previous: actual}, nil
	}
	return documentTags{current: actual, previous: other}, nil
}

// original 复查保存版本与该版本原文完全相符，不能用兼容标记代替原始校验。
func (t documentTags) original(raw []byte) string {
	if t.previous != "" && raw[17] == 'x' {
		return t.previous
	}
	return t.current
}

// markers 批量匹配两种标记，不拆开查询后各自认定唯一归属。
func (q CandidateQuery) markers() []string {
	if q.legacy != "" {
		return []string{q.Marker, q.legacy}
	}
	return []string{q.Marker}
}

// proposedID 仅核此次提议的密文，不打开历史原件。原标记已绑定种类，其他证件不扩展查询。
func (a ProfileAdoption) proposedID(row *ent.HcmPerSecret) (CandidateQuery, error) {
	q := CandidateQuery{Tenant: a.Tenant, Marker: *row.Marker}
	if a.Keys == nil || a.Keys.tenant != a.Tenant {
		return CandidateQuery{}, ErrPERDependency
	}
	raw, err := a.Keys.verify(row)
	defer clear(raw)
	if err != nil || !per.ResidentLetter("CN_ID", raw) {
		return q, err
	}
	// 原号码恰为相同格式的护照也须各查各的，不得混用。
	tags, err := a.Keys.documentTags("CN_ID", raw)
	if err != nil {
		return CandidateQuery{}, err
	}
	if tags.original(raw) == q.Marker {
		q.Marker, q.legacy, q.Document = tags.current, tags.previous, "CN_ID"
	}
	return q, nil
}
