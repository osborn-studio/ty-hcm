// 异动幂等摘要与证件匹配隔离用途，不将低熵工资或说明直接散列落库。
package envelope

import "encoding/hex"

// MoveDigest 只由已核验本企业的密封设施生成。
func (v *Envelope) MoveDigest(tenant int64, body []byte) (string, error) {
	if v == nil || v.tenant != tenant || len(body) == 0 || v.gcm == nil {
		return "", errSecret
	}
	mac := secretMAC(v.match, "PER/MOVE/", body)
	return hex.EncodeToString(mac[:]), nil
}
