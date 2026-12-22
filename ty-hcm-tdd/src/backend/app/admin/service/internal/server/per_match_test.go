// 真实选账会话下核对查重授权，不能让客户端提供可信证据。
package server_test

import (
	"fmt"
	"testing"
)

// perMatchPath 只开放只读查重。
const perMatchPath = "enterprise-personnel/match"

// matchRequest 使用受控行标识、版本和用户点击的目录对象。
func matchRequest() object {
	return object{"sourceKey": "row-a", "sourceVersion": "1", "objectId": "a"}
}

// TestPERMatchAccess 登录和人事入口授权本身都不能代替查重授权。
func TestPERMatchAccess(t *testing.T) {
	f := perFixture(t)
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "entry")
	a := directLogin(t, f, login)
	// 普通经办人不得借助来源键探测其他人员。
	a.call(t, perMatchPath, matchRequest(), 403)
	a.token = ""
	a.call(t, perMatchPath, matchRequest(), 401)
}

// TestPERMatchSourceMissing 查重动作只允许当前门店，缺少核准来源时不返回未命中。
func TestPERMatchSourceMissing(t *testing.T) {
	f := perFixture(t)
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "match")
	a := directLogin(t, f, login)
	checkPERProjection(t, a.call(t, perCapabilitiesPath, nil, 200), "match")
	q := matchRequest()
	a.call(t, perMatchPath, q, 404)
	// 客户端不得自行声明账套或更换目标门店。
	a.call(t, perMatchPath+"?bookId=8", q, 400)
	q["objectId"] = "b"
	a.call(t, perMatchPath, q, 403)
	q["sourceVersion"] = "1.0"
	a.call(t, perMatchPath, q, 400)
}

// TestPERMatchOverrides 来源和办理人不能被正文中的其他字段覆盖。
func TestPERMatchOverrides(t *testing.T) {
	m := newMatchEnv(t)
	for _, key := range []string{"personKey", "tenantId", "bookId", "staffNo", "verified", "numberRule", "company"} {
		q := matchRequest()
		q[key] = "foreign"
		perContractSafeBody(t, fmt.Sprint(m.reader.call(t, perMatchPath, q, 400)))
	}
}
