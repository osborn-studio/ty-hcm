// 账号新增复用平台凭据传输和散列，口令不写入接口响应。
package identity

import (
	"crypto/rand"
	"strings"
	"testing"
)

// TestOnboardPassword 登录可以验证生成的不可逆散列，非法口令不能签发。
func TestOnboardPassword(t *testing.T) {
	f := newFixture(t)
	encoded := f.encrypt(t, f.secret)
	hash, err := f.manager.OnboardPassword(encoded)
	expect(t, err, nil)
	if hash == "" || hash == encoded || hash == f.secret || !f.manager.verify(encoded, hash) {
		t.Fatal("初始化口令未按平台约定保存")
	}
	// 长度按字节，拒绝空白、非法编码与不可解密值。
	for _, secret := range []string{rand.Text()[:11], strings.Repeat(" ", 12), strings.Repeat("字", 25)} {
		if _, err := f.manager.OnboardPassword(f.encrypt(t, secret)); err == nil {
			t.Fatal("非法初始口令未拒绝")
		}
	}
	if _, err := f.manager.OnboardPassword(rand.Text()); err == nil {
		t.Fatal("错误的传输格式未拒绝")
	}
}

// TestSamePassword 比较的是明文，不合规则的密文都算不同。
func TestSamePassword(t *testing.T) {
	f := newFixture(t)
	one, other := f.encrypt(t, f.secret), f.encrypt(t, rand.Text())
	if !f.manager.SamePassword(one, one) {
		t.Fatal("同一口令应当相同")
	}
	// 两段都解不开时也不能当成相同。
	for _, pair := range [][2]string{{one, other}, {one, ""}, {"", ""}, {"bad", "bad"}} {
		if f.manager.SamePassword(pair[0], pair[1]) {
			t.Fatal("不同或不合规则的口令被当成相同")
		}
	}
}
