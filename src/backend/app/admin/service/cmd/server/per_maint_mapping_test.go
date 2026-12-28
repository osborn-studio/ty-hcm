// 同一来源映射在整批预检中唯一，不能由排列顺序决定期限或核准依据。
package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestMaintConversionDuplicateMap 重签合法单件，核对两种排列、依据冲突和完全重复。
func TestMaintConversionDuplicateMap(t *testing.T) {
	for _, name := range []string{"先短后长", "先长后短", "核准依据不同", "完全相同"} {
		t.Run(name, func(t *testing.T) {
			s := newG1Resume(t)
			s.duplicateMapping(t, name)
			s.assertDuplicateMapping(t, "")
			s.assertDuplicateMapping(t, "1")
		})
	}
}

// duplicateMapping 夹入另一件合法来源，整单拒绝也必须保留它的旧件。
func (s *g1ResumeState) duplicateMapping(t *testing.T, name string) {
	t.Helper()
	in := &s.base.transferInput
	other := in.Items[0].Conversion
	due, err := time.Parse(time.RFC3339Nano, other.Piece.Due)
	if err != nil {
		t.Fatal(err)
	}
	switch name {
	case "先短后长", "先长后短":
		other.Piece.Due = due.AddDate(0, 0, 1).Format(time.RFC3339Nano)
	case "核准依据不同":
		other.Piece.Proof = "different-approval"
	}
	// 修改后重新签章，排除原签名失效造成的拒绝。
	in.Items = append(in.Items, signConversion(t, other, s.base.private))
	if name == "先长后短" {
		in.Items[0], in.Items[2] = in.Items[2], in.Items[0]
	}
}

// assertDuplicateMapping 回执只列重复件的序号及固定原因，原文件、映射与两级历史均不变。
func (s g1ResumeState) assertDuplicateMapping(t *testing.T, execute string) {
	t.Helper()
	s.env["PLAT_PER_MAINT_EXECUTE"] = execute
	out, err := s.base.call(runConversionTransfer, s.base.transferInput, s.env)
	var receipt expectedRejectOutput
	d := json.NewDecoder(strings.NewReader(out))
	d.DisallowUnknownFields()
	if err == nil || !json.Valid([]byte(out)) || d.Decode(&receipt) != nil || len(receipt.Rejected) != 2 ||
		receipt.Rejected[0].Position != 1 || receipt.Rejected[1].Position != 3 ||
		receipt.Rejected[0].Reason != "SOURCE" || receipt.Rejected[1].Reason != "SOURCE" {
		t.Errorf("执行开关 %q 未按原顺序拒绝两条重复来源", execute)
	}
	s.assertUntouched(t)
}
