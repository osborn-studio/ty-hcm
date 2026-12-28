// 当前照片的真实比对异常和经办人明确选择的有效期均须核验。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER0036VerifyReading 一致以外的比对异常必须有人工说明。
func TestPER0036VerifyReading(t *testing.T) {
	for result, obs := range map[per.PhotoResult]per.Observation{
		per.Different: {Text: "另一合成姓名"}, per.Obscured: {Obscured: true}, per.ExpiredID: {Text: "2000-01-01"},
	} {
		t.Run(string(result), func(t *testing.T) {
			v := setupVerification22(t)
			field := per.IDName
			if result == per.ExpiredID {
				field = per.IDExpiry
			}
			j := v.job(t, field)
			// 使用实际比对记录，不能由请求指定识别结果。
			v.readForVerify36(t, j, obs, result)
			withVerifyForm36(t, v.originals21, func() {
				q := itemRequest36(itemTarget36(t, v.originals21), verifyItemKey37(field), j.Generation)
				q["readKey"] = viewKeyForAsset36(t, v.originals21, j.Asset, j.Edition)
				v.reader.call(t, verifyPath+"item/verify", q, 400)
				q["explanation"] = "已核对合成原件并确认识别误差"
				v.reader.call(t, verifyPath+"item/verify", q, 200)
			})
		})
	}
}

// readForVerify36 用实际领取原件和识别仓储落库已知异常。
func (v *verification22) readForVerify36(t *testing.T, j per.PhotoRequest, obs per.Observation, want per.PhotoResult) {
	t.Helper()
	repo, err := v.platform.PersonnelRecognitionRepo(v.ctx, "synthetic")
	ensure(t, err)
	lease, err := repo.Claim(v.ctx, j)
	ensure(t, err)
	raw, err := repo.Photo(v.ctx, lease)
	ensure(t, err)
	clear(raw)
	hint, err := repo.Finish(v.ctx, lease, obs)
	ensure(t, err)
	if hint.Result != want {
		t.Fatal("合成照片未生成预期异常", hint.Result)
	}
}

// TestPER0036VerifyExpiry 无读数时也要求明确选择，已过期须有说明且重放须同选择。
func TestPER0036VerifyExpiry(t *testing.T) {
	o := prepareItem36(t)
	q := itemRequest36(itemTarget36(t, o), "identity.expiry", 1)
	q["readKey"] = viewKey36(t, o)
	delete(q, "expired")
	o.reader.call(t, verifyPath+"item/verify", q, 400)
	q["expired"] = true
	o.reader.call(t, verifyPath+"item/verify", q, 400)
	q["explanation"] = "已向本人核实证件过期并正在换领"
	o.reader.call(t, verifyPath+"item/verify", q, 200)
	q["expired"] = false
	o.reader.call(t, verifyPath+"item/verify", q, 409)
}
