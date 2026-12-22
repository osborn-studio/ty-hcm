// 核准规则使用稳定键，禁止在复制时拼装或延期。
package roletemplate

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/rolepolicy"
	"testing"
	"time"
)

// TestCopyRules 只允许同一业务项内缩减对象和期限。
func TestCopyRules(t *testing.T) {
	src := rolepolicy.Rule{BookID: 1, SourceVersion: "v1", ItemID: "report", ObjectIDs: []string{"north", "south"}, Until: time.Now().UTC()}
	subset := src
	subset.ObjectIDs = []string{"south"}
	subset.Until = src.Until.Add(-time.Hour)
	if !subsetOf([]rolepolicy.Rule{subset}, []rolepolicy.Rule{src}) {
		t.Fatal("不接受合法缩减")
	}
	for _, alter := range []func(*rolepolicy.Rule){
		func(r *rolepolicy.Rule) { r.BookID = 2 }, func(r *rolepolicy.Rule) { r.ItemID = "pay" },
		func(r *rolepolicy.Rule) { r.ObjectIDs = []string{"other"} }, func(r *rolepolicy.Rule) { r.SourceVersion = "v2" },
		func(r *rolepolicy.Rule) { r.Until = src.Until.Add(time.Minute) },
	} {
		illegal := subset
		alter(&illegal)
		if subsetOf([]rolepolicy.Rule{illegal}, []rolepolicy.Rule{src}) {
			t.Fatal("复制扩大了核准项")
		}
	}
}

// TestWireRules 验证大整数、时间、重复和空对象，避免静默省略非法项。
func TestWireRules(t *testing.T) {
	r := &api.TemplateRule{BookId: "9007199254740993", ItemId: "report", SourceVersion: "v1", ObjectIds: []string{"west"}, Until: "2030-01-01T12:00:00+08:00"}
	out, err := parseRules([]*api.TemplateRule{r})
	if err != nil || wireRules(out)[0].BookId != r.BookId || wireRules(out)[0].Until != "2030-01-01T04:00:00Z" {
		t.Fatal("时刻或编号丢失")
	}
	if _, err = parseRules([]*api.TemplateRule{r, r}); err == nil {
		t.Fatal("重复项")
	}
	for _, value := range []string{"0", "01", "+1", "-1", "9223372036854775808"} {
		r.BookId = value
		if _, err = parseRules([]*api.TemplateRule{r}); err == nil {
			t.Fatal("非法账套", value)
		}
	}
	r.BookId = "1"
	r.ObjectIds = nil
	if _, err = parseRules([]*api.TemplateRule{r}); err == nil {
		t.Fatal("空对象")
	}
}
