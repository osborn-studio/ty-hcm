// 工号与永久号分账。这里只接受服务端在企业锁内取得的核准资料。
package perstore

import (
	"regexp"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/per"
)

// StaffLimit 是五位公司工号的最后一个可发流水。
const StaffLimit = 99999

// staffPrefix 在大写转换前排除非英文字母，防止 Unicode 折叠。
var staffPrefix = regexp.MustCompile("^[a-zA-Z]{1,59}$")

// StaffSeriesReview 由已核准修订、全量在离职名册和当前序列共同还原。
type StaffSeriesReview struct {
	Rule        NumberRule // 已核准的编号政策
	Company     string     // 目标公司稳定键
	PreparedBy  string     // 具备配置权限的实际自然人根
	CheckedBy   string     // 另一位获权复核人根
	Complete    bool       // 全部历史来源和在途结果已核清
	VerifiedMax int32      // 双人核准最大流水，旧格式由原册另证
	PreviousMax int32      // 已发、上次核准和计数器的最大下限
	History     []string   // 本公司全部旧号，不能按在职状态裁剪
}

// staffKey 只接受已经规范化的业务键，不静默改写证据。
func staffKey(value string) bool {
	key, err := per.BusinessKey(value)
	return err == nil && key == value
}

// independentReview 传入已按别名和代理关系还原的自然人。
func independentReview(a, b string) bool {
	return staffKey(a) && staffKey(b) && a != b
}

// Check 检查同一企业的公司简称目录并返回可交给 NextNumber 的规则，不发号。
func (r StaffSeriesReview) Check(prefixes map[string]string) (NumberRule, error) {
	rule := r.Rule
	// 先验原始简称，再核双人及旧册。
	if !staffPrefix.MatchString(rule.Prefix) || rule.Width != 5 || !staffKey(r.Company) || !independentReview(r.PreparedBy, r.CheckedBy) {
		return NumberRule{}, ErrNumberRule
	}
	rule.Prefix = strings.ToUpper(rule.Prefix)
	// 公司可换版，不可借换版抢用其他公司的简称。
	for company, prefix := range prefixes {
		if company != r.Company && strings.EqualFold(prefix, rule.Prefix) {
			return NumberRule{}, ErrSeriesPolicy
		}
	}
	// 复用永久号的序列键校验，强制按原键取数。
	if key, err := checkNumberRule(rule); err != nil || key != rule.Series || !r.coversHistory(rule.Prefix) {
		return NumberRule{}, ErrNumberRule
	}
	return rule, nil
}

// coversHistory 仅按目标前缀核五位流水，旧格式文本（含前零）不参与自动换算。
func (r StaffSeriesReview) coversHistory(prefix string) bool {
	if !r.Complete || r.VerifiedMax > StaffLimit || r.PreviousMax < 0 || r.VerifiedMax < r.PreviousMax {
		return false
	}
	return StaffHistoryCovered(prefix, r.VerifiedMax, r.History)
}

// StaffHistoryCovered 查核准水位是否覆盖旧号，离职人员和仅作别号的号码也永久保留。
func StaffHistoryCovered(prefix string, maximum int32, history []string) bool {
	if !staffPrefix.MatchString(prefix) || maximum < 0 || maximum > StaffLimit {
		return false
	}
	for _, no := range history {
		if !staffKey(no) {
			return false
		}
		if len(no) != len(prefix)+5 || !strings.EqualFold(no[:len(prefix)], prefix) {
			continue
		}
		// 只把五位数字作为本规则的下限，不能改写旧号。
		value, err := strconv.ParseUint(no[len(prefix):], 10, 32)
		if err == nil && value > uint64(maximum) {
			return false
		}
	}
	return true
}

// StaffCandidate 仅用于锁内排查拟发号码是否撞号，不作为提交预留或发号结果。
func StaffCandidate(rule NumberRule, maximum int32) (string, error) {
	if rule.Width != 5 || !staffPrefix.MatchString(rule.Prefix) || !uppercasePrefix(rule.Prefix) || maximum < 0 {
		return "", ErrNumberRule
	}
	return formatNumber(rule, int64(maximum)+1)
}
