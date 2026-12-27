// P102 通过实际分项设置预览检查店长写权与本人必填项。
package server_test

import "testing"

// TestPER0057StoreWrites 同一独立店版只改一格，不能让读者写姓名或手机，也不能向本人开放内部意见。
func TestPER0057StoreWrites(t *testing.T) {
	l := newFieldLab13(t)
	l.appoint13(t)
	l.initMatrix13(t)
	for _, cell := range [][3]string{
		{"storeView", "name", "write"}, {"storeView", "phone", "write"},
		{"selfView", "opinion", "read"}, {"selfView", "phone", "none"},
	} {
		q := form13(t, l.reader, 4002)
		matrixCells13(q, cell[0])[cell[1]] = cell[2]
		// 预览给出违规提示，真正的拒绝发生在提交阶段。
		if preview13(t, l.reader, q)["mandatoryViolation"] != true {
			t.Fatal("预览未指出越界", cell)
		}
		l.reader.call(t, fieldsPath13+"save", q, 400)
		// 被拒的独立版不能改变下次打开时的有效设置。
		if matrixCells13(form13(t, l.reader, 4002), cell[0])[cell[1]] == cell[2] {
			t.Fatal("越权设置已保存", cell)
		}
	}
}
