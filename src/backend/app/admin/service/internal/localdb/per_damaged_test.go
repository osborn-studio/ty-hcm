// 即使重新签发，已损坏的结构也不得被当成可重新安装的旧版。
package localdb

import "testing"

// TestPER0003ResignedDamage 批准前已存在的枚举差异不能通过重签转正。
func TestPER0003ResignedDamage(t *testing.T) {
	d := perInstallFixture(t)
	p := rehearsePER(t, d)
	signPERPermit(t, p)
	if err := d.Prepare(t.Context()); err != nil {
		t.Fatal("合成基线安装失败")
	}
	// 在签发新许可前破坏目录，排除只因旧许可失效而拒绝。
	damagePER(t, d, "替换允许枚举")
	before := perRead(t, d)
	stamp := perObjectStamp(t, d)
	p.Before, p.Restored = before, before
	signPERPermit(t, p)
	if before.Stage != "PARTIAL" || d.Prepare(t.Context()) == nil {
		t.Fatal("重新签发放行了已损坏目录")
	}
	if perObjectStamp(t, d) != stamp || perRead(t, d).Fingerprint != before.Fingerprint {
		t.Fatal("拒绝前已改写结构")
	}
}
