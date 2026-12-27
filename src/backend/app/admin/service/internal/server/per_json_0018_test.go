// 保留原始 HTTP 字节，避免二次序列化掩盖重复键、长整数、空值或字段别名。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// rawCase18 每项独立对照实际状态和对外原因。
type rawCase18 struct {
	path   string // 固定业务路由
	raw    string // 原始消息
	status int    // HTTP 状态
	reason string // 稳定原因
}

// send18 带伪造版本、授权、停用和跟踪头，不能改变服务端判定。
func (c rawCase18) send18(t *testing.T, f *fixture) []byte {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+c.path, strings.NewReader(c.raw))
	req.Header.Set("Content-Type", "application/json")
	if f.token != "" {
		req.Header.Set("Authorization", "Bearer "+f.token)
	}
	for _, key := range []string{"X-Hcm-Personnel-Entry", "X-Hcm-Personnel-Legacy", "X-Hcm-Book-Id", "X-Hcm-Tenant-Id", "X-Hcm-Actor", "X-Hcm-Admin", "X-Trace-Id"} {
		req.Header.Set(key, "1")
	}
	// 客户端声明的停用值不能替代服务启动配置。
	req.Header.Set("PLAT_PER_LEGACY_DISABLED", "0")
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	body := out.Body.Bytes()
	if out.Code != c.status || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("状态或缓存错误 %d，预期 %d", out.Code, c.status)
	}
	if c.reason != "" {
		c.error18(t, body)
	}
	return body
}

// error18 原因、错误整数、拒绝元数据和服务端生成的跟踪号必须成套返回。
func (c rawCase18) error18(t *testing.T, body []byte) {
	t.Helper()
	var out object
	ensure(t, json.Unmarshal(body, &out))
	meta, _ := out["metadata"].(object)
	trace, _ := meta["traceId"].(string)
	if out["reason"] != c.reason || out["code"] != float64(c.status) || len(trace) < 10 || trace == "1" || out["message"] == "" {
		t.Errorf("原因或元数据不符，实际 %v，预期 %s", out["reason"], c.reason)
	}
	if bytes.Contains(body, []byte("sensitive-0018")) || out["data"] != nil {
		t.Fatal("错误内容泄露输入或业务信息")
	}
}

// wideDraft18 在隔离库构造超过 JS 精确整数上限的实际原单、修订及版本。
func wideDraft18(t *testing.T, a *approvalEnv) {
	t.Helper()
	a.reader.call(t, draftPath+"create", draftCreate(), 200)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	r := db.HcmRevision.Query().OnlyX(ctx)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	c := tx.HcmCase.Create().SetID(9007199254740993).SetTenantID(1).SetBookID(1).SetCompanyKey("co1").SetBusinessCode("PER").SetObjectKey(rand.Text()).SaveX(ctx)
	tx.HcmRevision.Create().SetID(9007199254740995).SetTenantID(1).SetBookID(1).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).SetVersion(9007199254740997).
		SetOwnerMemberID(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).SetSubjectKey(*r.SubjectKey).SetFormKey(r.FormKey).SetFormVersion(r.FormVersion).
		SetPayload(r.Payload).SetApprovalState("DRAFT").ExecX(ctx)
	ensure(t, tx.Commit())
}

// target18 全部原始编号及版本使用规范文本。
const target18 = `{"objectId":"a","sourceKey":"row-a","sourceVersion":"1","revisionId":"9007199254740995","revisionNo":"1","expectedVersion":"9007199254740997"}`

// TestPER0018JSON 逐项核长编号、版本、空值、掩码、伪造请求头和错误码。
func TestPER0018JSON(t *testing.T) {
	a := legacyFixture18(t)
	wideDraft18(t, a)
	cutover18(t, a)
	before := legacyCounts18(t, a.fixture)
	read := draftPath + "read"
	body := rawCase18{read, target18, 200, ""}.send18(t, a.reader)
	checkNumbers18(t, body)
	guest := *a.reader
	// 复用同一读取凭据，只移除登录身份以验证认证先于对象查找。
	guest.token = ""
	rawCase18{read, target18, 401, "SESSION_INVALID"}.send18(t, &guest)
	rawCase18{read, target18, 403, "PER_FORBIDDEN"}.send18(t, a.checker)
	badNumbers18(t, a.reader)
	masks18(t, a.reader)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("错误输入有写入")
	}
}

// badNumbers18 区分缺失、空、数值、别名、重复、越界和不存在的主键。
func badNumbers18(t *testing.T, f *fixture) {
	t.Helper()
	for _, v := range []struct {
		value  string
		code   int
		reason string
	}{
		// 主键必须是规范十进制字符串，缺值和非规范写法均拒绝。
		{`null`, 400, "PER_INVALID"}, {`""`, 400, "PER_INVALID"}, {`"01"`, 400, "PER_INVALID"}, {`"0"`, 400, "PER_INVALID"},
		{`9007199254740997`, 400, "CODEC"}, {`9.0`, 400, "CODEC"}, {`"9223372036854775808"`, 400, "PER_INVALID"},
		{`"9007199254740998"`, 409, "PER_CONFLICT"}, {`"1","expectedVersion":"1"`, 400, "CODEC"},
	} {
		t.Run("版本"+v.value, func(t *testing.T) {
			raw := strings.Replace(target18, `"9007199254740997"`, v.value, 1)
			rawCase18{draftPath + "read", raw, v.code, v.reason}.send18(t, f)
		})
	}
	rawCase18{draftPath + "read", strings.Replace(target18, "9007199254740995", "9007199254740996", 1), 404, "PER_NOT_FOUND"}.send18(t, f)
	rawCase18{draftPath + "read", strings.Replace(target18, "revisionId", "revision_id", 1), 400, "PER_INVALID"}.send18(t, f)
	rawCase18{draftPath + "read", strings.Replace(target18, `"revisionId"`, `"tenantId":1,"revisionId"`, 1), 400, "PER_INVALID"}.send18(t, f)
	rawCase18{draftPath + "read", strings.Replace(target18, `,"expectedVersion":"9007199254740997"`, "", 1), 400, "PER_INVALID"}.send18(t, f)
}

// masks18 非法字段与空值先拒绝，合法内容也只能拿到停用提示。
func masks18(t *testing.T, f *fixture) {
	t.Helper()
	head := strings.TrimSuffix(target18, "}") + `,"requestId":"sensitive-0018",`
	for _, tail := range []string{
		`"updateMask":"staffNo","data":{"staffNo":null}}`,
		`"updateMask":"staffNo,staffNo","data":{"staffNo":"0007"}}`,
		`"updateMask":"staffNo","data":{"staffNo":"0007","note":"sensitive-0018"}}`,
		`"updateMask":"data","data":{"staffNo":"0007"}}`,
		`"updateMask":"staffNo","data":null}`,
		`"updateMask":"note","clearNote":true}`,
	} {
		// 非法修改掩码不能借停用提示绕过请求校验。
		rawCase18{draftPath + "save", head + tail, 400, "PER_INVALID"}.send18(t, f)
	}
	rawCase18{draftPath + "save", head + `"updateMask":"note","data":{"note":"sensitive-0018"}}`, 403, "PER_FORBIDDEN"}.send18(t, f)
	rawCase18{draftPath + "save", head + `"updateMask":"staffNo","data":{"staffNo":"0007"}}`, 409, "PER_LEGACY_DISABLED"}.send18(t, f)
	rawCase18{draftPath + "save", head + `"updateMask":"staffNo","data":{"staffNo":"0007","staffNo":"0008"}}`, 400, "CODEC"}.send18(t, f)
}

// TestPER0018StoppedVersions 停用操作的非规范修订或请求号必须拒绝，不能看作一个可受理的旧请求。
func TestPER0018StoppedVersions(t *testing.T) {
	a := legacyFixture18(t)
	saved := a.reader.call(t, draftPath+"create", draftCreate(), 200)
	cutover18(t, a)
	for key, value := range map[string]string{"revisionNo": "01", "expectedVersion": "1.0", "requestId": "has space"} {
		t.Run(key, func(t *testing.T) {
			in := draftSave(saved, "staffNo", "0008")
			in[key] = value
			if a.reader.call(t, draftPath+"save", in, 400)["reason"] != "PER_INVALID" {
				t.Fatal("错误版本未拒绝")
			}
		})
	}
}

// checkNumbers18 检查原文字节中的双引号，不能经浮点数再转回文本。
func checkNumbers18(t *testing.T, body []byte) {
	t.Helper()
	var raw map[string]json.RawMessage
	ensure(t, json.Unmarshal(body, &raw))
	for key, want := range map[string]string{"caseId": "9007199254740993", "revisionId": "9007199254740995", "version": "9007199254740997", "revisionNo": "1", "sourceVersion": "1"} {
		if string(raw[key]) != "\""+want+"\"" {
			t.Fatal("编号未作为十进制文本传输", key)
		}
	}
}
