package hr

import (
	"strings"
	"testing"

	"oshrm/internal/reply"
)

// TestHRAddress 只接受 https，本机回环地址除外。末尾的斜线去掉，大小写统一。
func TestHRAddress(t *testing.T) {
	good := map[string]string{
		"https://hr.example.com":       "https://hr.example.com",
		" https://HR.Example.com/ ":    "https://hr.example.com",
		"https://hr.example.com:8443/": "https://hr.example.com:8443",
		"http://127.0.0.1:5000":        "http://127.0.0.1:5000",
		"http://localhost:5000":        "http://localhost:5000",
		"http://[::1]:5000":            "http://[::1]:5000",
	}
	for in, want := range good {
		got, err := Address(in)
		if err != nil || got != want {
			t.Errorf("%q 得到 %q %v", in, got, err)
		}
	}
}

// TestHRAddressRefuse 明文、带口令、带路径和写法奇怪的都拒绝，报错不重复原文。
func TestHRAddressRefuse(t *testing.T) {
	bad := []string{"", "hr.example.com", "http://hr.example.com", "ftp://hr.example.com", "https://", "https://u:secretword@hr.example.com",
		"https://hr.example.com/secretword", "https://hr.example.com?a=secretword", "https://hr.example.com#secretword", "https:hr.example.com",
		"http://localhost.secretword.com", "http://127.0.0.1.secretword.com", "http://10.0.0.1", "https://hr.example.com\n.secretword", "https://hr example.com",
		"https://hr.example.com:99999", "https://hr.exаmple.com", "file:///etc/hosts"}
	for _, in := range bad {
		got, err := Address(in)
		if err == nil {
			t.Errorf("%q 应当拒绝，却得到 %q", in, got)
		} else if f := reply.AsFault(err); f.Code != reply.Validation || strings.Contains(f.Error(), "secretword") {
			t.Errorf("%q 的报错不对：%v", in, err)
		}
	}
}

// TestHRLink 只接受站内路径，别的一律不给。
func TestHRLink(t *testing.T) {
	const base = "https://hr.example.com"
	if got := link(base, "/hr/todo?case=1"); got != base+"/hr/todo?case=1" {
		t.Errorf("站内路径得到 %q", got)
	}
	for _, bad := range []reply.Text{"", "hr", "//evil.example.com", `/\evil.example.com`, "https://evil.example.com", "@evil.example.com", ".evil.example.com", "/a b", "/甲", "/a\"b"} {
		if got := link(base, bad); got != "" {
			t.Errorf("%q 应当不给地址，却得到 %q", bad, got)
		}
	}
}
