// 登记签发、核实和发单共用同一规范正文、范围及来源摘要，不写死测试摘要或空来源。
package directory

import "fmt"

// EntryRegistrationDigestInput 是登记签发和发单复核共用的规范输入。
type EntryRegistrationDigestInput struct {
	Tenant        uint32 // 企业
	Book          int64  // 办理账套
	Company       string // 实际公司
	Store         string // 授权门店
	SourceKey     string // 已核来源键，手工无来源为空
	SourceVersion string // 已核来源版本，手工无来源为空
	SourceDigest  string // 已核来源摘要，手工无来源为空
	Key           string // 登记号
	Login         string // 核准登录名
	Name          string // 核准姓名
}

// EntryRegistrationDigests 登记签发与复核的规范摘要。
type EntryRegistrationDigests struct {
	Source      string // 受控来源摘要或手工无来源标记摘要
	Body        string // 含账号选择的规范正文摘要
	Scope       string // 登记范围摘要
	VerifiedRef string // 核实凭据引用
}

// NewEntryRegistrationDigests 按同一规范生成登记摘要与核实引用。
func NewEntryRegistrationDigests(in EntryRegistrationDigestInput) EntryRegistrationDigests {
	source, verified := entrySourceDigest(in)
	return EntryRegistrationDigests{
		Source:      source,
		Body:        orgDigest("PER_ENTRY_BODY", source, in.Key, in.Login, in.Name),
		Scope:       orgDigest("PER_ENTRY_SCOPE", source, in.Store, in.Company, in.Key),
		VerifiedRef: verified,
	}
}

// entrySourceDigest 有外部核准来源用其摘要，手工直接发起用受控标记而不拼空来源。
func entrySourceDigest(in EntryRegistrationDigestInput) (string, string) {
	if in.SourceKey != "" && in.SourceVersion != "" {
		return in.SourceDigest, fmt.Sprintf("source:%s:%s", in.SourceKey, in.SourceVersion)
	}
	source := orgDigest("PER_ENTRY_MANUAL_SOURCE", in.Tenant, in.Book, in.Company, in.Store)
	return source, "manual:" + source
}
