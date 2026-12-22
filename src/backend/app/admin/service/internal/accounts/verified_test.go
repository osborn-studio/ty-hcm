// 受控管理人办理只读取本账套核准人员。
package accounts

import (
	"os"
	"path/filepath"
	"testing"
)

// TestVerifiedPerson 不接受同名跨账套或空键。
func TestVerifiedPerson(t *testing.T) {
	name := filepath.Join(t.TempDir(), "people.json")
	data := []byte(`[{"tenantId":1,"bookId":"2","personKey":"k","name":"甲","evidenceRef":"r"}]`)
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAT_VERIFIED_PEOPLE_FILE", name)
	p, err := VerifiedPerson(1, 2, "k")
	if err != nil || p.EvidenceRef != "r" {
		t.Fatal("核准身份未读取")
	}
	if _, err = VerifiedPerson(1, 3, "k"); err == nil {
		t.Fatal("跨账套")
	}
	if _, err = VerifiedPerson(1, 2, ""); err == nil {
		t.Fatal("空人员键")
	}
}
