// 离职满期后名册不再给原件入口，与单件查看使用同一份保留判定。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
)

// TestPER58ExitPhotoDue 离职刚确认时原件可看，满期后事项仍未结清也要收起入口。
func TestPER58ExitPhotoDue(t *testing.T) {
	a := exitPhotos82(t)
	now := time.Now().Add(time.Duration(a.offset.Load()))
	a.retentionAt82(now)
	q, photos := a.photoTargets82(t)
	require.NotEmpty(t, photos)
	target := photos[0].(object)
	body := object{"caseId": target["caseId"], "assetId": target["assetId"], "edition": target["edition"], "daily": q}
	require.NotEmpty(t, a.reader.call(t, verifyPath+"material/view", body, 200)["readKey"])
	// 七项交接都没有回执，满期后属于暂缓清除，不是继续可看。
	a.retentionAt82(now.AddDate(0, 7, 0))
	_, photos = a.photoTargets82(t)
	require.Empty(t, photos)
}

// exitPhotos82 正式入职、离职并确认，名册经办另有证件和卡照的查看项。
func exitPhotos82(t *testing.T) *formalExit52 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: func(rows []object) []object { return formalExitCatalog52(detailCatalog5(rows)) }})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.grant52(t, x.maker.User.UserID, "handle")
	a.issue52(t)
	a.grant52(t, a.account, "confirm_exit")
	a.confirm51(t)
	return a
}

// retentionAt82 只移动保留判定时点。业务日不动，避免授权先到期而掩盖结果。
func (a *formalExit52) retentionAt82(at time.Time) {
	original := a.platform.Materials
	a.platform.Materials = func(tenant int64) data.SecretRepo {
		repo := original(tenant)
		repo.Uses = data.RetentionRepo{}.At(at).Uses()
		return repo
	}
}

// photoTargets82 从已离职页签打开该工作，返回查询定位和原件入口。
func (a *formalExit52) photoTargets82(t *testing.T) (object, []any) {
	t.Helper()
	q := object{"day": a.last.AddDate(0, 0, 1).Format(time.DateOnly), "tab": "EXITED"}
	page := a.reader.call(t, dailyPath61+"list", q, 200)
	require.Equal(t, float64(1), page["total"])
	q["snapshot"], q["key"] = page["snapshot"], page["items"].([]any)[0].(object)["key"]
	item := a.reader.call(t, dailyPath61+"detail", q, 200)["items"].([]any)[0].(object)
	photos, _ := item["photoTargets"].([]any)
	return q, photos
}
