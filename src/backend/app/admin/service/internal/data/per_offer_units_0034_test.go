// 由密封的工资组取计薪单位，不信任填写对象自带的展示值。
package data

import "testing"

// TestPER0034OfferHistory 老版安排仅在外层保存单位，嵌套值和核准项冲突时仍读核准项。
func TestPER0034OfferHistory(t *testing.T) {
	for _, raw := range []string{
		`{"Arrangement":{"PayAmount":"5120.00"},"Unit":"元/月","Currency":"CNY"}`,
		`{"Arrangement":{"PayAmount":"5120.00","PayUnit":"元/小时","Currency":"USD"},"Unit":"元/月","Currency":"CNY"}`,
	} {
		v, err := projectOffer([]byte(raw))
		if err != nil || v.PayUnit != "元/月" || v.Currency != "CNY" || v.PayAmount != "5120.00" {
			t.Fatal("投影未采用工资组的单位和币种")
		}
	}
	// 不允许只取金额后靠默认单位补齐。
	for _, raw := range []string{`{"Arrangement":{"PayAmount":"1"},"Currency":"CNY"}`, `{"Arrangement":{"PayAmount":"1"},"Unit":"元/月"}`} {
		if v, err := projectOffer([]byte(raw)); err == nil || v.PayAmount != "" {
			t.Fatal("无核准计量信息仍返回金额")
		}
	}
}
