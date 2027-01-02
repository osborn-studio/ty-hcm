// 正式详情必须读实际资料用途，不查旧来源卡片。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0062FormalDetail 名册行不展示卡号，有权详情读工作的现值。
func TestPER0062FormalDetail(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	openFirst60(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	page := checkDaily61(t, x, "ACTIVE", 1)
	row := page["items"].([]any)[0].(object)
	require.NotContains(t, row["fields"], "bank.number")
	q := object{"day": x.day, "tab": "ACTIVE", "snapshot": page["snapshot"], "key": row["key"]}
	detail := x.reader.call(t, dailyPath61+"detail", q, 200)
	item := detail["items"].([]any)[0].(object)
	require.Equal(t, "合成银行", item["fields"].(object)["bank.name"])
	// 卡号默认遮住，点「查看」才给完整内容并留一条记录。
	require.Equal(t, "000000000001", x.openMasked16(t, q, item, "bank.number"))
}
