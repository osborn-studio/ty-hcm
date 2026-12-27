// 结合真实的字段矩阵核对本人和代录的当前填写边界。
package per_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
)

// step0035 指定补两项，仅账户资料仍沿用现有在职版本。
func step0035() per.FillStep {
	return per.FillStep{Subject: "employee", Mode: "SELF", Stage: "SUPPLEMENT", Revision: 12, Version: 5, Epoch: 4,
		Allowed: []string{"phone", "identity.photo"}, Requested: map[string]string{"phone": "请核对电话", "identity.photo": "照片需重拍"}, ReadOnly: []string{"bank.number"}}
}

// TestPER0035Supplement 即使目录授权很宽，也只能改被点名的两项。
func TestPER0035Supplement(t *testing.T) {
	step := step0035()
	for _, key := range []string{"phone", "identity.photo", "name", "bank.number", "salary", "payGroup", "position", "opinion", "balance"} {
		c := sample12("selfFill", key, true)
		c.stage("SUPPLEMENT")
		a := per.EntryRight{Request: c.req, Access: c.access, Grants: []policy.Grant{c.grant}}
		if step.CanEdit(a) {
			t.Fatal("无当前矩阵仍可填写")
		}
		// 取得生效矩阵后还要逐项对照本次点名补交范围。
		a.Matrix = per.InitialFieldMatrix()
		ok := step.CanEdit(a)
		if ok != (key == "phone" || key == "identity.photo") {
			t.Fatal("定项补交失效", key)
		}
	}
	delete(step.Requested, "phone")
	if step.Valid() {
		t.Fatal("缺少单项原因")
	}
}

// TestPER0035Submit 提交检查勾选、补齐、只读确认及实际页版本，代录后本人不可再自行填写。
func TestPER0035Submit(t *testing.T) {
	s := step0035()
	q := per.FillSubmission{Actor: "employee", Revision: 12, Version: 5, Epoch: 4, Truth: true, Provided: []string{"phone", "identity.photo"}, Confirmed: []string{"bank.number"}}
	if !s.Accept(q) {
		t.Fatal("完整补交未通过")
	}
	// 单独改变声明、代次或确认集合，其他输入保持完整。
	for _, change := range []func(*per.FillSubmission){
		func(v *per.FillSubmission) { v.Truth = false }, func(v *per.FillSubmission) { v.Actor = "other" }, func(v *per.FillSubmission) { v.Version-- },
		func(v *per.FillSubmission) { v.Epoch-- }, func(v *per.FillSubmission) { v.Revision-- }, func(v *per.FillSubmission) { v.Provided = v.Provided[:1] },
		func(v *per.FillSubmission) { v.Confirmed = nil }, func(v *per.FillSubmission) { v.Provided = append(v.Provided, "salary") },
	} {
		v := q
		change(&v)
		if s.Accept(v) {
			t.Fatal("缺项、越权或旧页仍可提交")
		}
	}
	// 切到代录后，即使沿用完整填写内容也不能再按本人提交。
	s.Mode = "PROXY"
	if s.Accept(q) {
		t.Fatal("代录后本人仍能填")
	}
}
