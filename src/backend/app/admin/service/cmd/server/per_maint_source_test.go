// 转换迁出的来源指令核对：库内能查到的原指令必须已完成。
package main

import (
	"encoding/json"
	"testing"
)

// TestMaintConversionRejectsUnfinishedCommand 来源指令未完成的旧件拒绝且不迁出。
func TestMaintConversionRejectsUnfinishedCommand(t *testing.T) {
	s := newG1State(t)
	// 原指令只被受理未完成，签名和其余来源都有效，只差库内指令结果。
	_, key, item := s.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", commandOutcome: "ACCEPTED"},
		[]byte("synthetic-source-a"))
	out, err := s.call(runConversionTransfer, s.transfer(item), g1ExecEnv(s))
	var got conversionTransferReceipt
	if err == nil || json.Unmarshal([]byte(out), &got) != nil || len(got.Rejected) != 1 || got.Rejected[0].Reason != "SOURCE" {
		t.Fatalf("原指令未完成的旧件未被拒绝：%v %s", err, out)
	}
	// 被拒件不得迁出：源件仍在原位，不产生映射和历史。
	if countTable(t, s.f, "hcm_per_archive_map") != 0 || !fileExists(s.root+"/"+key) || countEvents(t, s.f, maintConversionTransferAction) != 0 {
		t.Fatal("原指令未完成的旧件被拒绝前已迁出或登记历史")
	}
}
