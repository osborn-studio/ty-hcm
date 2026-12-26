// 清除清单须覆盖全部内容去向。无关敏感字段和业务留存信息不因同表而误删。
package per

import "testing"

// TestPER0056Coverage 任意漏查一处都不得当作资料已可清。
func TestPER0056Coverage(t *testing.T) {
	s := PurgeScope{Locations: AllPurgeLocations, Certificate: true, Verified: true}
	for _, location := range []PurgeLocation{
		OriginalSecret, WorkingDraft, ApprovalSnapshot, StaffRoster, SearchCache, PhotoReading,
		TemporaryUpload, ImportExport, FileAttachment, RestrictedNote, AuthorizedCopy, RecoveryCopy,
	} {
		missing := s
		missing.Locations &^= location
		if missing.Ready() {
			t.Fatal("漏查清除范围仍可删除")
		}
	}
	checkCoverage56(t, s)
}

// checkCoverage56 核实前和不可拆分的混件都需保留原件。
func checkCoverage56(t *testing.T, s PurgeScope) {
	if !s.Ready() {
		t.Fatal("完整清单无法使用")
	}
	s.Mixed = true
	if s.Ready() {
		t.Fatal("未保全其他人就删除")
	}
	s.Preserved = true
	if !s.Ready() {
		t.Fatal("已核实的分件仍无法处理")
	}
}

// TestPER0056Scope 不得以通用资料类型替代已核实的证卡内容。
func TestPER0056Scope(t *testing.T) {
	s := PurgeScope{Certificate: true}
	for _, item := range []string{"ID", "CARD", "ASSET", "REPORT", "READING", "REASON"} {
		if !s.Covers(item) || (PurgeScope{}).Covers(item) {
			t.Fatal("证卡内容判定不正确")
		}
	}
	// 保留本人登记姓名、工号、任职、标记，电话和薪酬另有用途规则。
	for _, item := range []string{"NAME", "STAFF", "EMPLOYMENT", "MARKER", "PHONE", "PAY", "TEMP", "", "UNKNOWN"} {
		if s.Covers(item) {
			t.Fatal("无关资料误入清单")
		}
	}
}
