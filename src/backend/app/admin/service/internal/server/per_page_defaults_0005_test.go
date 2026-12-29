// 首屏的空筛选在真实路由中与省略字段等价。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0005DefaultsHTTP 覆盖浏览器首屏参数及错误字段的拒绝。
func TestPERPage0005DefaultsHTTP(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	openFirst60(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	q := object{"tab": "ACTIVE", "filters": object{}, "fields": []string{}, "page": 0, "descending": false, "search": ""}
	page := x.reader.call(t, dailyPath61+"list", q, 200)
	require.Equal(t, x.day, page["day"])
	require.Len(t, page["items"], 1)
	// 错误大小写与 null 都不能被当作空筛选。
	q["Filters"] = object{}
	x.reader.call(t, dailyPath61+"list", q, 400)
	delete(q, "Filters")
	q["filters"] = nil
	x.reader.call(t, dailyPath61+"list", q, 400)
}

// TestPERPage0005DeclareDefaults 保存并上传后只提交真实性声明，省略空集合重试仍是同一受理。
func TestPERPage0005DeclareDefaults(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, f := x.selfOpen0035(t, x.register0037(t))
	selfSaveFlow0035(t, x, v, f)
	selfUploadFlow0035(t, x, v, f)
	q := v.selfChangeBody0035(t, nil, rand.Text())
	q["truth"], q["mask"], q["values"] = true, []string{}, object{}
	receipt := f.call(t, "my-entry/declare", q, 200)
	require.Equal(t, "VERIFY", receipt["stage"])
	// 浏览器重试时允许省略这两个空集合。
	delete(q, "mask")
	delete(q, "values")
	replay := f.call(t, "my-entry/declare", q, 200)
	require.Equal(t, receipt["version"], replay["version"])
	require.Equal(t, 1, v.selfEvidenceCount(t, "ENTRY_TRUTH"))
}
