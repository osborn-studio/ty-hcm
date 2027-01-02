// 在职名单退回后按原内容重交，走正式预检、送核和核对接口。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER58OpeningResend 退回原因消除后，内容一字未改也能重新送核，在办期间仍不得重复。
func TestPER58OpeningResend(t *testing.T) {
	x, _ := prepareMissing60(t, "ID")
	content := supplementFile60(t, missingRow60())
	first := submitSupplement60(t, x, content)
	check := openingCheck60(first)
	check["decision"], check["returnReason"] = "RETURN", "同一人正在办理入职，请办完后再交"
	require.Equal(t, "RETURNED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	// 重交另立一组，不能改写已退回的原组。
	again := submitSupplement60(t, x, content)
	require.NotEqual(t, first["groupId"], again["groupId"])
	// 换一个请求号再交同样内容，仍由在办的原单拦住。
	q := openingRequest60("rule-HISTORY", content)
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	x.reader.call(t, openingPath60+"submit", q, 409)
	reviewSupplement60(t, x, again)
}
