// 名册和详情里的工资只给有权的人：看以前的日期另要历史工资权，只管到岗的人一项都拿不到。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPERDailyPayHistory 当天的金额和以前的金额分开授权，不能拿当天的权限套用到以前。金额都先遮住，点「查看」才给。
func TestPERDailyPayHistory(t *testing.T) {
	for name, history := range map[string]bool{"只有当天权限": false, "另有历史权限": true} {
		t.Run(name, func(t *testing.T) {
			x := startFormalWith0037(t, formalOptions0037{Extend: payCatalog(history)})
			openFirst60(t, x)
			x.handleLong(t)
			before := x.day
			day, err := time.Parse(time.DateOnly, before)
			ensure(t, err)
			today := day.AddDate(0, 0, 1).Format(time.DateOnly)
			x.choose0037(t, today)
			// 当天两种授权都看得到，证明这三项本来有值。
			now, amount := x.payOn(t, today)
			require.NotEmpty(t, amount)
			if history {
				old, paid := x.payOn(t, before)
				require.Equal(t, amount, paid)
				require.Equal(t, []any{now["salaryUnit"], now["currency"]}, []any{old["salaryUnit"], old["currency"]})
				return
			}
			x.payClosed(t, before)
		})
	}
}

// handleLong 给经办办理权，有效期盖过后面拨到的次日中午。只给一天的话，上午跑到那时已经到期。
func (x *formal0037) handleLong(t *testing.T) {
	t.Helper()
	q := directRequest(t, x.fixture, x.maker.User.UserID, "GRANT")
	q["itemId"] = "per.handle"
	q["until"] = time.Now().UTC().AddDate(0, 0, 3).Format(time.RFC3339)
	grantDocument(t, directApproval(t, x.fixture, q))
	directCommit(t, x.fixture, q)
}

// payOn 某一天的详情不带金额，点「查看」才取到，计薪单位和币种照常显示。
func (x *formal0037) payOn(t *testing.T, day string) (object, string) {
	t.Helper()
	q, item := x.dailyItem(t, day)
	require.NotContains(t, item, "salary")
	require.Contains(t, maskOf16(item), "salary")
	require.NotEmpty(t, item["salaryUnit"])
	require.NotEmpty(t, item["currency"])
	return item, x.openMasked16(t, q, item, "salary")
}

// payClosed 没有历史工资权限时，以前那天整项不提示，直接要也被拒，不留查看记录。
func (x *formal0037) payClosed(t *testing.T, day string) {
	t.Helper()
	q, item := x.dailyItem(t, day)
	for _, key := range []string{"salary", "salaryUnit", "currency"} {
		require.NotContains(t, item, key)
	}
	require.NotContains(t, maskOf16(item), "salary")
	reads := x.reads16("SALARY")
	require.NotContains(t, x.reader.call(t, maskReveal16, maskQuery16(q, "salary"), 403), "value")
	require.Equal(t, reads, x.reads16("SALARY"))
}

// TestPERDailyPayArrival 只管到岗的人不能用名册查工资组，同一人另有经办权时按经办的范围显示。
func TestPERDailyPayArrival(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: detailCatalog3})
	openFirst60(t, x)
	q := object{"day": x.day, "tab": "ACTIVE"}
	only := reviewAgent28(t, x, "arrival", "execute")
	only.call(t, dailyPath61+"list", q, 403)
	// 两种职责都有时，取经办允许看的范围。
	both := reviewAgent28(t, x, "both", "execute", "handle")
	page := both.call(t, dailyPath61+"list", q, 200)
	require.NotEmpty(t, page["items"])
	require.Contains(t, page["items"].([]any)[0].(object)["fields"], "payGroup")
}

// payCatalog 经办能看当天工资，历史工资按场景另给。
func payCatalog(history bool) func([]object) []object {
	return func(rows []object) []object {
		rows = detailCatalog3(rows)
		for _, row := range rows {
			if row["action"] == "handle" && history {
				row["profile"].(object)["fields"].(object)["history.salary"] = []string{"read"}
			}
		}
		return rows
	}
}

// dailyItem 按指定日期先查名册，再打开第一位员工的详情，连同这次定位一起返回。
func (x *formal0037) dailyItem(t *testing.T, day string) (object, object) {
	t.Helper()
	q := object{"day": day, "tab": "ACTIVE"}
	page := x.reader.call(t, dailyPath61+"list", q, 200)
	require.NotEmpty(t, page["items"])
	q["snapshot"], q["key"] = page["snapshot"], page["items"].([]any)[0].(object)["key"]
	return q, x.reader.call(t, dailyPath61+"detail", q, 200)["items"].([]any)[0].(object)
}
