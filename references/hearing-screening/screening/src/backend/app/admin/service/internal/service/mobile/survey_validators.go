package mobile

import (
	"regexp"

	mobileV1 "go-wind-admin/api/gen/go/mobile/service/v1"
)

// 字段格式正则(PRD §5.4)
const (
	activityCodePattern    = `^ACT-\d{8}-\d{2,3}$`
	policyVersionPattern   = `^v\d+\.\d+(-\d{8})?$`
	clientRequestIDPattern = `^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-4[0-9a-fA-F]{3}-[89ab][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$` // UUID v4
)

// 答卷明细 payload 上限(防超长攻击,PRD §5.4)
const maxAnswersPayloadSize = 256 * 1024

var (
	reActivityCode  = regexp.MustCompile(activityCodePattern)
	rePolicyVersion = regexp.MustCompile(policyVersionPattern)
	reClientRequest = regexp.MustCompile(clientRequestIDPattern)
)

// validateActivityCode 校验活动编码格式。
func validateActivityCode(code string) error {
	if !reActivityCode.MatchString(code) {
		return mobileV1.ErrorBadRequest("invalid activityCode")
	}
	return nil
}

// validatePolicyVersion 校验隐私政策版本格式。
func validatePolicyVersion(v string) error {
	if !rePolicyVersion.MatchString(v) {
		return mobileV1.ErrorBadRequest("invalid policyVersion")
	}
	return nil
}

// validateClientRequestID 校验幂等键(UUID v4)格式。
func validateClientRequestID(id string) error {
	if !reClientRequest.MatchString(id) {
		return mobileV1.ErrorBadRequest("invalid clientRequestId")
	}
	return nil
}

// validatePayloadSize 校验 answers_payload 大小(≤256KB)。
func validatePayloadSize(payload []byte) error {
	if len(payload) > maxAnswersPayloadSize {
		return mobileV1.ErrorBadRequest("answers payload too large (≤256KB)")
	}
	return nil
}

// valueInOptions 作答值是否在快照选项 value 集合内(F9 membership,QUE option.value 无正则)。
func valueInOptions(value string, options []optionScore) bool {
	// 线性扫:选项数小,无需 map
	for _, o := range options {
		if o.Value == value {
			return true
		}
	}
	return false
}

// multiSelectCountOK 多选数量是否在 [minSel,maxSel] 区间(minSel/maxSel≤0 表不限,QUE 不解析)。
func multiSelectCountOK(n, minSel, maxSel int) bool {
	// 下限:≤0 视为不设
	if minSel > 0 && n < minSel {
		return false
	}
	// 上限:≤0 视为不设
	if maxSel > 0 && n > maxSel {
		return false
	}
	return true
}
