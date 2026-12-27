// 本人专用入口经真实 HTTP 登录、读取、暂存、分块上传和提交，不手工写命令或回执。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// selfPath0037 本人入口与选账、人员编号无关，只带当前单据。
const selfRead0037Path = "my-entry/read"

// selfOpen0035 从真实登记激活并登录本人专用入口。
func (x *formal0037) selfOpen0035(t *testing.T, d *ent.HcmPerDocket) (*intake0035, *fixture) {
	t.Helper()
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store, d: d}
	o.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	v := &intake0035{originals21: o, ctx: x.ctx}
	v.platform.Materials = func(int64) data.SecretRepo { return v.store }
	s := x.session0037(t, v)
	return v, x.selfLogin0037(t, v, s)
}

// selfLogin0037 本人用签发后的账号真实登录，不复用管理员令牌。
func (x *formal0037) selfLogin0037(t *testing.T, v *intake0035, s identity.EntryScope) *fixture {
	t.Helper()
	user := v.db.Client.User.GetX(v.ctx, s.User)
	password := x.logins[v.d.SubjectKey]
	if password == "" {
		t.Fatal("本人账号缺少本次登录口令")
	}
	return perLoginHTTP(t, x.fixture, object{"username": *user.Username, "password": password, "grant_type": "password"})
}

// selfRead0037 页面读取只返回本人当前单据和当前版本。
func (v *intake0035) selfRead0037(t *testing.T, f *fixture) object {
	t.Helper()
	got := f.call(t, selfRead0037Path, object{"caseId": strconv.FormatInt(v.d.CaseID, 10)}, 200)
	v.refresh0037(t)
	if got["version"] != strconv.FormatInt(v.d.Version, 10) {
		t.Fatalf("读取版本不一致：%v", got["version"])
	}
	return got
}

// selfSave0037 暂存只提交掩码内的改动项。
func (v *intake0035) selfSave0037(t *testing.T, f *fixture, values map[string]string) {
	t.Helper()
	body := v.selfBody0037(t, values)
	got := f.call(t, "my-entry/save", body, 200)
	v.refresh0037(t)
	if got["stage"] != v.d.Stage || got["version"] != strconv.FormatInt(v.d.Version, 10) {
		t.Fatalf("暂存回执不匹配：%v", got)
	}
}

// selfDeclare0037 声音齐全后才提交，确认项随声明一并带上。
func (v *intake0035) selfDeclare0037(t *testing.T, f *fixture, view object) {
	t.Helper()
	body := v.selfBody0037(t, nil)
	body["truth"] = true
	if confirm, ok := view["confirm"].(map[string]any); ok && len(confirm) > 0 {
		body["confirm"] = confirm
	}
	got := f.call(t, "my-entry/declare", body, 200)
	v.refresh0037(t)
	if got["stage"] != "VERIFY" {
		t.Fatalf("声明后未进入核验：%v", got["stage"])
	}
}

// selfBody0037 只带当前页面版本和最小变更，空集合不出现。
func (v *intake0035) selfBody0037(t *testing.T, values map[string]string) object {
	t.Helper()
	v.refresh0037(t)
	body := object{"caseId": strconv.FormatInt(v.d.CaseID, 10), "requestId": rand.Text(),
		"revision": strconv.FormatInt(v.d.RevisionID, 10), "version": strconv.FormatInt(v.d.Version, 10),
		"epoch": strconv.FormatInt(v.d.FillEpoch, 10)}
	if len(values) == 0 {
		return body
	}
	mask := make([]any, 0, len(values))
	for key := range values {
		mask = append(mask, key)
	}
	body["mask"], body["values"] = mask, values
	return body
}

// selfPhoto0037 按声明、分块、合件三步上传，块大小沿用正式限制，返回原上传定位供重试。
func (v *intake0035) selfPhoto0037(t *testing.T, f *fixture, kind string) object {
	t.Helper()
	raw := draftImage(t)
	v.refresh0037(t)
	base := v.selfPhotoBase0035(t, kind, raw)
	got := f.call(t, "my-entry/photo", selfPhase0037(base, "BEGIN"), 200)
	if got["uploadId"] == nil || got["uploadId"] == "0" {
		t.Fatalf("未受理上传：%v", got)
	}
	// 每块单独摘要并沿用同一请求号与页面版本。
	v.selfPhotoParts0037(t, f, base, raw)
	done := f.call(t, "my-entry/photo", selfPhase0037(base, "ATTACH"), 200)
	if done["assetId"] == nil || done["assetId"] == "0" {
		t.Fatalf("未归单：%v", done)
	}
	// 核看原件时须与实际归单的本件字节比对。
	if kind == "ID_BOTH" {
		v.body = raw
	}
	v.refresh0037(t)
	return base
}

// selfPhotoBase0035 一次上传的页面定位与文件元数据。
func (v *intake0035) selfPhotoBase0035(t *testing.T, kind string, raw []byte) object {
	t.Helper()
	return object{"caseId": strconv.FormatInt(v.d.CaseID, 10), "requestId": rand.Text(),
		"revision": strconv.FormatInt(v.d.RevisionID, 10), "version": strconv.FormatInt(v.d.Version, 10),
		"epoch": strconv.FormatInt(v.d.FillEpoch, 10), "category": kind, "sequence": 1, "extension": "png",
		"edition": v.selfEdition0037(t, kind), "size": strconv.Itoa(len(raw)), "digest": fmt.Sprintf("%x", sha256.Sum256(raw))}
}

// selfPhotoParts0037 按正式块大小逐块上传，末块只取剩余长度。
func (v *intake0035) selfPhotoParts0037(t *testing.T, f *fixture, base object, raw []byte) {
	t.Helper()
	rest := raw
	for i := 1; len(rest) > 0; i++ {
		part := rest[:min(len(rest), perstore.ChunkSize)]
		q := selfPhase0037(base, "PART")
		q["ordinal"], q["partDigest"] = i, fmt.Sprintf("%x", sha256.Sum256(part))
		q["content"] = base64.StdEncoding.EncodeToString(part)
		// 分块摘要只覆盖当前块原文。
		f.call(t, "my-entry/photo", q, 200)
		rest = rest[len(part):]
	}
}

// selfPhase0037 每次只换阶段字段，请求号与版本保持一致。
func selfPhase0037(base object, phase string) object {
	q := object{}
	for key, value := range base {
		q[key] = value
	}
	q["phase"] = phase
	return q
}

// selfEdition0037 从当前原单读取下一版，替换照片必须递增而不能重发旧版。
func (v *intake0035) selfEdition0037(t *testing.T, kind string) string {
	t.Helper()
	var c data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &c))
	if kind == "BANK_CARD" {
		return strconv.FormatInt(c.Card.Edition+1, 10)
	}
	for _, file := range c.Originals.Files {
		if file.Category == kind {
			return strconv.FormatInt(file.Edition+1, 10)
		}
	}
	return "1"
}

// refresh0037 每步后只按库内当前版本继续。
func (v *intake0035) refresh0037(t *testing.T) {
	t.Helper()
	v.d = v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID)
}
