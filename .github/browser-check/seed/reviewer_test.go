//go:build uxacceptance

package localdb

import (
	"crypto/rand"
	"fmt"
)

// reviewer 让演示用户四成为第二位系统管理员，这个人原来没有任何权限。账号对应员工要一位提交、另一位核对，只有一位管理员办不成。
// people 是还没有账号的核准人员。增设的管理员本人也必须在这份名单里。
func (x *otherRun) reviewer(c kv, people ...string) {
	const user, person = 4, "demo-4"
	x.people(append(people, person)...)
	c["managers"] = append(c["managers"].([]kv), kv{"userId": user, "personKey": person})
	x.publish("PLAT_SCOPE_CATALOG_FILE", []kv{c})
	admin := x.signIn("demo_admin", "1")
	admin.promote(user)
	x.everyBook(user)
	x.vars["PLAT_REVIEWER"] = "demo_zhang"
}

// everyBook 用户管理要管全部启用的账套才能进。另外两个品牌账套没有用户管理入口，照演示样本的写法直接入库，期限与总账套相同。
func (x *otherRun) everyBook(user int) {
	x.sql(fmt.Sprintf(`INSERT INTO hcm_assignment(tenant_id,book_id,valid_from,valid_until,membership_id,binding_id,role_id,assigned_by,reason)
 SELECT 1,g.book_id,a.valid_from,a.valid_until,a.membership_id,a.binding_id,1,1,'合成样本管理授权'
 FROM hcm_assignment a JOIN hcm_grant g ON g.rule_key='hcm:platform:manage' AND g.book_id IN(2,3) WHERE a.book_id=1 AND a.membership_id=%[1]d;
 INSERT INTO hcm_member_scope(tenant_id,book_id,valid_from,valid_until,assignment_id,grant_id,role_id,scope_kind,scope_key,include_children,source_version,reason,date_from,date_to)
 SELECT 1,a.book_id,a.valid_from,a.valid_until,a.id,g.id,1,'BOOK',a.book_id::text,false,'adminseed:role:1:v1','合成样本管理授权','2026-11-07','2027-02-28'
 FROM hcm_assignment a JOIN hcm_grant g ON g.book_id=a.book_id AND g.rule_key='hcm:platform:manage' WHERE a.book_id IN(2,3) AND a.membership_id=%[1]d;`, user))
}

// promote 走真实的增设管理员，期限到原管理员的截止为止。
func (c *caller) promote(user int) {
	const path = "enterprise-users/editor"
	var version any
	for _, raw := range c.call("users?all=true", nil)["items"].([]any) {
		if row := raw.(kv); row["id"] == float64(user) {
			version = row["version"]
		}
	}
	v := c.call(fmt.Sprint(path, "?userId=", user), nil)
	until := c.call("hcm/administrators?userId=0", nil)["gapAt"]
	in := kv{"directory": kv{"id": user, "requestKey": rand.Text(), "data": kv{}, "expectedVersion": version}, "guardVersion": v["guardVersion"],
		"accountVersion": v["account"].(kv)["version"], "reason": "增设第二位系统管理员", "administrator": kv{"action": "ADD", "until": until}}
	c.call(path+"/preview", in)
	c.call(path+"/apply", in)
}
