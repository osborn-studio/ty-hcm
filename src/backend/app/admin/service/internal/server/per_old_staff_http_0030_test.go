// 发起入职的原册核对独立于启用名单，所有核对动作经真实选账请求。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"maps"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
)

const oldStaffPath = "enterprise-personnel/old-staff/"

// oldStaff0030 只保留经接口取得的登记与核对目标。
type oldStaff0030 struct {
	verifyGrant object // 核对人的原始授权
	*formal0037
	issue  object // 原发单请求
	form   object // 原册与核实记录
	file   []byte // 合成证明
	target object // 核对修订和版本
	grant  object // 经办人的原任职查看权
}

// beginOldStaff0030 双方都有原任职查看权，核对人另有核验资格。
func (x *formal0037) beginOldStaff0030(t *testing.T) *oldStaff0030 {
	t.Helper()
	x.prepareApplicant0037(t, formalApplicant0037{})
	z := &oldStaff0030{formal0037: x, issue: x.issueRequest0037("reg-" + rand.Text()), file: draftImage(t)}
	z.grant = perDirect(t, x.fixture, float64(x.maker.User.UserID), "roster")
	perDirect(t, x.fixture, x.account, "roster")
	z.verifyGrant = perDirect(t, x.fixture, x.account, "verify")
	z.form = object{"issue": z.issue, "company": "co1", "store": "4001", "formerName": x.person.Name, "number": "0009",
		"from": "2021-01-01", "until": "2022-01-01", "note": "当面核对原任职证明与本人相符", "requestId": rand.Text(),
		"extension": "png", "size": fmt.Sprint(len(z.file)), "digest": fmt.Sprintf("%x", sha256.Sum256(z.file))}
	return z
}

// attach0030 真实分块归单并检查核准之前不可直接发单。
func (z *oldStaff0030) attach0030(t *testing.T) {
	t.Helper()
	draft := z.reader.call(t, oldStaffPath+"prepare", z.form, 200)
	z.reader.call(t, oldStaffPath+"prepare", z.form, 409)
	z.reader.call(t, issuePath, z.issue, 409)
	q := object{"revisionId": draft["revisionId"], "expectedVersion": draft["version"], "phase": "BEGIN"}
	z.reader.call(t, oldStaffPath+"upload", q, 200)
	// 正式分块各自校验，合件后再与整件原文对照。
	for offset := 0; offset < len(z.file); offset += perstore.ChunkSize {
		raw := z.file[offset:min(len(z.file), offset+perstore.ChunkSize)]
		part := maps.Clone(q)
		part["phase"], part["ordinal"], part["partDigest"], part["content"] = "PART", 1+offset/perstore.ChunkSize, fmt.Sprintf("%x", sha256.Sum256(raw)), base64.StdEncoding.EncodeToString(raw)
		z.reader.call(t, oldStaffPath+"upload", part, 200)
	}
	q["phase"] = "ATTACH"
	pending := z.reader.call(t, oldStaffPath+"upload", q, 200)
	require.Equal(t, "PENDING", pending["state"])
	z.target = object{"revisionId": draft["revisionId"], "expectedVersion": pending["version"]}
	z.reader.call(t, issuePath, z.issue, 409)
}

// check0030 工作台只能核对本版，传输完毕还必须确认已展示。
func (z *oldStaff0030) check0030(t *testing.T) object {
	t.Helper()
	tasks := z.checker.call(t, oldStaffPath+"tasks", object{"name": z.person.Name, "page": 1, "pageSize": 20}, 200)
	items := tasks["items"].([]any)
	require.Len(t, items, 1)
	require.Equal(t, "0009", items[0].(map[string]any)["number"])
	z.reader.call(t, oldStaffPath+"view", z.target, 403)
	read := z.checker.call(t, oldStaffPath+"view", z.target, 200)
	require.Equal(t, base64.StdEncoding.EncodeToString(z.file), read["content"])
	require.Equal(t, z.form["note"], read["note"])
	q := maps.Clone(z.target)
	q["readKey"] = read["readKey"]
	// 只收到文件但尚无展示回执时不能核准。
	d := maps.Clone(q)
	d["requestId"], d["decision"] = rand.Text(), "CONFIRM"
	d["person"], d["company"], d["history"], d["number"] = true, true, true, true
	z.reader.call(t, oldStaffPath+"decide", d, 403)
	z.checker.call(t, oldStaffPath+"decide", d, 409)
	z.checker.call(t, oldStaffPath+"shown", q, 200)
	return d
}

// formalRoster0030 不预写登记、修订、核对行或认领证据。
func (x *formal0037) formalRoster0030(t *testing.T) (*intake0035, data.RosterClaim) {
	t.Helper()
	z := x.beginOldStaff0030(t)
	z.attach0030(t)
	d := z.check0030(t)
	d["number"] = false
	x.checker.call(t, oldStaffPath+"decide", d, 400)
	d["number"] = true
	done := x.checker.call(t, oldStaffPath+"decide", d, 200)
	require.Equal(t, "PASS", done["state"])
	x.checker.call(t, oldStaffPath+"decide", d, 409)
	v := z.issueOld0030(t)
	rev, err := strconv.ParseInt(z.target["revisionId"].(string), 10, 64)
	ensure(t, err)
	return v, data.RosterClaim{Number: "0009", Proof: done["proof"].(string), RevisionID: rev, Subject: v.d.SubjectKey, CheckedBy: "m2"}
}

// issueOld0030 原姓名或账号选择变化不能带走旧号。保留本人填写、送审前各核验。
func (z *oldStaff0030) issueOld0030(t *testing.T) *intake0035 {
	t.Helper()
	wrong := maps.Clone(z.issue)
	wrong["name"] = "另一人"
	z.reader.call(t, issuePath, wrong, 409)
	got := z.reader.call(t, issuePath, z.issue, 200)
	require.Equal(t, "FILL", got["state"])
	id, err := strconv.ParseInt(got["docketId"].(string), 10, 64)
	ensure(t, err)
	v := z.fill0037(t, z.db.Client.HcmPerDocket.GetX(z.ctx, id))
	v.verifyAllEntries37(t)
	v.refresh0037(t)
	z.checker.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	return v
}

// TestPER0030OldStaffGuards 退补换版、异主和失权都不能认领。
func TestPER0030OldStaffGuards(t *testing.T) {
	z := startFormal0037(t).beginOldStaff0030(t)
	z.attach0030(t)
	d := z.check0030(t)
	z.checker.call(t, oldStaffPath+"decide", object{"revisionId": d["revisionId"], "expectedVersion": d["expectedVersion"], "requestId": rand.Text(), "decision": "RETURN"}, 200)
	z.reader.call(t, issuePath, z.issue, 409)
	z.form["previousId"], z.form["requestId"] = d["revisionId"], rand.Text()
	z.attach0030(t)
	z.checker.call(t, oldStaffPath+"decide", d, 409)
	next := z.check0030(t)
	// 换版后旧展示回执失效。
	old := maps.Clone(next)
	old["readKey"] = d["readKey"]
	z.checker.call(t, oldStaffPath+"decide", old, 409)
	z.conflict0030(t, next)
}

// conflict0030 另一份原册先认领同一号码，再撤经办人查看权。
func (z *oldStaff0030) conflict0030(t *testing.T, d object) {
	t.Helper()
	rev, err := strconv.ParseInt(d["revisionId"].(string), 10, 64)
	ensure(t, err)
	db := z.db.Client
	db.HcmPerStaffOwner.Create().SetTenantID(1).SetCompanyKey("co1").SetStaffNo("0009").SetSubjectKey("another").SetProofKey("other").SetRevisionID(rev).ExecX(z.ctx)
	z.checker.call(t, oldStaffPath+"decide", d, 409)
	revokeGrant26(t, z.formal0037, z.grant)
	z.checker.call(t, oldStaffPath+"decide", d, 403)
	z.reader.call(t, issuePath, z.issue, 409)
}

// TestPER0030OldStaffDesk 汇总工作台只能向有核对资格且非本人的 HR 展示。
func TestPER0030OldStaffDesk(t *testing.T) {
	z := startFormal0037(t).beginOldStaff0030(t)
	z.attach0030(t)
	q := object{"tab": "pending"}
	mine := z.reader.call(t, approvalPath+"desk", q, 200)
	require.Empty(t, mine["items"])
	desk := z.checker.call(t, approvalPath+"desk", q, 200)
	require.NotEmpty(t, desk["items"])
	item := desk["items"].([]any)[0].(object)
	require.Contains(t, item["title"], "核实原工号")
	require.Contains(t, item["title"], z.person.Name)
	require.Contains(t, item["title"], "0009")
	require.Equal(t, z.target["revisionId"], item["resultRef"])
}

// TestPER0030OldStaffEmployee 原账号已绑定的本人不能变成无档新人，尤其不能交由本人核号。
func TestPER0030OldStaffEmployee(t *testing.T) {
	z := startFormal0037(t).beginOldStaff0030(t)
	z.issue["login"] = "independent_checker"
	z.reader.call(t, oldStaffPath+"prepare", z.form, 409)
}

// TestPER0030OldStaffChanged 改变独立修订版本后，不可借展示回执核准。
func TestPER0030OldStaffChanged(t *testing.T) {
	z := startFormal0037(t).beginOldStaff0030(t)
	z.attach0030(t)
	d := z.check0030(t)
	rev, err := strconv.ParseInt(d["revisionId"].(string), 10, 64)
	ensure(t, err)
	z.db.Client.HcmRevision.UpdateOneID(rev).AddVersion(1).ExecX(z.ctx)
	z.checker.call(t, oldStaffPath+"decide", d, 409)
	z.reader.call(t, issuePath, z.issue, 409)
}

// TestPER0030OldStaffRegrant 撤销核对权后旧页禁用，再授也须重新打开并核对。
func TestPER0030OldStaffRegrant(t *testing.T) {
	z := startFormal0037(t).beginOldStaff0030(t)
	z.attach0030(t)
	d := z.check0030(t)
	revoke := directRequest(t, z.fixture, z.account, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = z.verifyGrant["id"], z.verifyGrant["version"]
	directCommit(t, z.fixture, revoke)
	z.checker.call(t, oldStaffPath+"decide", d, 403)
	perDirect(t, z.fixture, z.account, "verify")
	z.checker.call(t, oldStaffPath+"decide", d, 409)
	z.checker.call(t, oldStaffPath+"decide", z.check0030(t), 200)
}

// TestPER0030OldStaffRegistration 核对期间原登记更换本人后必须重新核实。
func TestPER0030OldStaffRegistration(t *testing.T) {
	z := startFormal0037(t).beginOldStaff0030(t)
	z.attach0030(t)
	d := z.check0030(t)
	z.seedRegistration0037(t, z.issue["registration"].(string), "different-applicant", "verified")
	z.checker.call(t, oldStaffPath+"decide", d, 409)
	z.reader.call(t, issuePath, z.issue, 409)
}

// TestPER0030OldStaffIssueScope 核准后失去原任职查看权，仍不能发单。
func TestPER0030OldStaffIssueScope(t *testing.T) {
	z := startFormal0037(t).beginOldStaff0030(t)
	z.attach0030(t)
	z.checker.call(t, oldStaffPath+"decide", z.check0030(t), 200)
	revokeGrant26(t, z.formal0037, z.grant)
	z.reader.call(t, issuePath, z.issue, 403)
}
