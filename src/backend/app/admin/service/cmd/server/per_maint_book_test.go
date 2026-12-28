// 转换迁出的账套范围：清单来源账套与登录选账不一致即拒绝。
package main

import (
	"encoding/json"
	"testing"
)

// TestMaintConversionRejectsForeignBook 来源账套与登录选账不一致的清单件拒绝且不迁出。
func TestMaintConversionRejectsForeignBook(t *testing.T) {
	s := newG1State(t)
	// 旧件来源落在同企业另一账套：签名有效、库内来源可核，只差账套与登录不符。
	other := s.f.secondBook(t)
	_, key, item := s.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", bookID: other.ID}, []byte("synthetic-book-a"))
	out, err := s.call(runConversionTransfer, s.transfer(item), g1ExecEnv(s))
	var got conversionTransferReceipt
	if err == nil || json.Unmarshal([]byte(out), &got) != nil || len(got.Rejected) != 1 || got.Rejected[0].Reason != "BOOK" {
		t.Fatalf("跨账套清单未被按账套拒绝：%v %s", err, out)
	}
	// 被拒件不得迁出：源件仍在原位，不产生映射，也不在登录账套下留下分件历史。
	if countTable(t, s.f, "hcm_per_archive_map") != 0 || !fileExists(s.root+"/"+key) || countEvents(t, s.f, maintConversionTransferAction) != 0 {
		t.Fatal("跨账套清单被拒绝前已迁出或登记历史")
	}
}
