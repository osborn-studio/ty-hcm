// 换卡新卡照片经正式分块上传归单，提交复用该来源单据，换照使旧核对立即失效。
package server_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	dk "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

const materialPath27 = "enterprise-personnel-profile/material"

// cardUploadBase27 按 protojson 规范构造分块公共字段，零值字段不写入正文。
func cardUploadBase27(personID, basis, requestID string, edition int64, raw []byte) object {
	sum := sha256.Sum256(raw)
	return object{"personId": personID, "requestId": requestID, "purpose": "CARD", "category": "BANK_CARD", "basis": basis,
		"sequence": 1, "edition": fmt.Sprint(edition), "extension": "png", "size": fmt.Sprint(len(raw)),
		"digest": fmt.Sprintf("%x", sum)}
}

// clone27 复制请求对象，避免后续阶段改写原字段。
func clone27(in object) object {
	out := object{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

// runMaterialUpload27 走完 BEGIN、全部分块和 ATTACH，返回归单回执。
func runMaterialUpload27(t *testing.T, f *fixture, base object, raw []byte) object {
	t.Helper()
	begin := clone27(base)
	begin["phase"] = "BEGIN"
	if code, got := postCard27(f, materialPath27, begin); code != 200 {
		t.Fatalf("材料首传失败 %d %v", code, got)
	}
	for ordinal, start := 1, 0; start < len(raw); ordinal, start = ordinal+1, start+40960 {
		end := min(start+40960, len(raw))
		chunk := raw[start:end]
		part := clone27(base)
		part["phase"], part["ordinal"] = "PART", ordinal
		part["content"] = base64.StdEncoding.EncodeToString(chunk)
		part["partDigest"] = fmt.Sprintf("%x", sha256.Sum256(chunk))
		code, got := postCard27(f, materialPath27, part)
		if code != 200 || fmt.Sprint(got["received"]) != fmt.Sprint(ordinal) {
			t.Fatalf("材料分块 %d 失败 %d %v", ordinal, code, got)
		}
	}
	attach := clone27(base)
	attach["phase"] = "ATTACH"
	code, got := postCard27(f, materialPath27, attach)
	if code != 200 || got["state"] != "ATTACHED" {
		t.Fatalf("材料归单失败 %d %v", code, got)
	}
	return got
}

// cardUpload27 以换卡意图完成分块归单。
func cardUpload27(t *testing.T, f *fixture, personID, basis, requestID string, edition int64, raw []byte) object {
	t.Helper()
	return runMaterialUpload27(t, f, cardUploadBase27(personID, basis, requestID, edition, raw), raw)
}

// cardSubmitIn27 组装引用正式上传原件的换卡提交请求。
func cardSubmitIn27(t *testing.T, x *formal0037, person int64, basis object, upload object, requestID string) object {
	t.Helper()
	holder := x.db.Client.HcmPerPerson.GetX(x.ctx, person).DisplayName
	return object{"personId": fmt.Sprint(person), "requestId": requestID, "basis": basis["basis"], "bank": "工商银行",
		"number": "0000123412341234", "holder": holder, "photoId": fmt.Sprint(upload["assetId"]),
		"photoEdition": fmt.Sprint(upload["assetEdition"]), "reason": "本人换卡"}
}

// cardUses27 隔离库合成识别只核当前原件仍保留，不触发清除。
type cardUses27 struct{}

func (cardUses27) Classify(_ context.Context, _ *ent.Tx, uses []data.PurgeUse) (map[data.PurgeUse]data.PurgeDecision, error) {
	out := map[data.PurgeUse]data.PurgeDecision{}
	for _, u := range uses {
		out[u] = data.PurgeKeep
	}
	return out, nil
}

func (cardUses27) scopes(_ context.Context, _ *ent.Tx, links []data.SecretLink) (map[data.SecretLink]per.PurgeScope, error) {
	out := map[data.SecretLink]per.PurgeScope{}
	for _, k := range links {
		out[k] = per.PurgeScope{Certificate: true}
	}
	return out, nil
}

// TestPER0027CardPhotoUploadHTTP 正式上传后提交、核看并采用，未归单前不建正式原件。
func TestPER0027CardPhotoUploadHTTP(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: cardCatalog27})
	one := x.employ0037(t, formalApplicant0037{})
	x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
	old := x.cardCurrent27(t, one.PersonID)
	read := object{"personId": fmt.Sprint(one.PersonID)}
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	raw := draftImage(t)
	requestID := rand.Text()
	base := cardUploadBase27(read["personId"].(string), basis["basis"].(string), requestID, 1, raw)
	// 无换卡权限的核对人不能首传或归单。
	bad := clone27(base)
	bad["phase"] = "BEGIN"
	require.Equal(t, 403, func() int { c, _ := postCard27(x.checker, materialPath27, bad); return c }())
	// 扩展名、槽位和大小类型检查在进入上传仓储前拒绝。
	bad["extension"] = "gif"
	require.Equal(t, 400, func() int { c, _ := postCard27(x.reader, materialPath27, bad); return c }())
	bad = clone27(base)
	bad["phase"], bad["category"] = "BEGIN", "PROOF"
	require.Equal(t, 400, func() int { c, _ := postCard27(x.reader, materialPath27, bad); return c }())
	// 首传后未归单不得产生正式原件；错误分块摘要被拒后可继续正确上传。
	beforeAssets := x.db.Client.HcmPerAsset.Query().CountX(x.ctx)
	probeID := rand.Text()
	probeBase := cardUploadBase27(read["personId"].(string), basis["basis"].(string), probeID, 1, raw)
	begin := clone27(probeBase)
	begin["phase"] = "BEGIN"
	require.Equal(t, 200, func() int { c, _ := postCard27(x.reader, materialPath27, begin); return c }())
	require.Equal(t, beforeAssets, x.db.Client.HcmPerAsset.Query().CountX(x.ctx))
	first := raw[:40960]
	part := clone27(probeBase)
	part["phase"], part["ordinal"] = "PART", 1
	part["content"], part["partDigest"] = base64.StdEncoding.EncodeToString(first), fmt.Sprintf("%x", sha256.Sum256([]byte("wrong")))
	require.Equal(t, 400, func() int { c, _ := postCard27(x.reader, materialPath27, part); return c }())
	require.Equal(t, beforeAssets, x.db.Client.HcmPerAsset.Query().CountX(x.ctx))
	// 真实分块和归单走同一请求号。
	upload := cardUpload27(t, x.reader, read["personId"].(string), basis["basis"].(string), requestID, 1, raw)
	require.Equal(t, "ATTACHED", upload["state"])
	require.NotEmpty(t, upload["caseId"])
	require.NotEmpty(t, upload["revisionId"])
	require.NotEmpty(t, upload["secretUid"])
	require.Equal(t, fmt.Sprint(beforeAssets+1), fmt.Sprint(x.db.Client.HcmPerAsset.Query().CountX(x.ctx)))
	asset := x.db.Client.HcmPerAsset.GetX(x.ctx, cardID27(t, upload["assetId"]))
	require.Equal(t, "BANK_CARD", asset.Category)
	require.Equal(t, int64(1), asset.Edition)
	require.Nil(t, asset.SupersededAt)
	// 归档来源原单是换卡单，归单密文用途指向本人和公司。
	docket := x.db.Client.HcmPerDocket.Query().Where(dk.CaseID(cardID27(t, upload["caseId"]))).OnlyX(x.ctx)
	require.Equal(t, "CARD", docket.Kind)
	require.Equal(t, "CARD", docket.Stage)
	require.Equal(t, one.PersonID, *docket.PersonID)
	// 提交复用该来源单据，不另建一笔原单。
	submitRequest := rand.Text()
	in := cardSubmitIn27(t, x, one.PersonID, basis, upload, submitRequest)
	out := x.submit27(t, in, one.PersonID)
	require.Equal(t, "PENDING", out["state"])
	require.Equal(t, "1", fmt.Sprint(out["generation"]))
	row := x.db.Client.HcmPerReview.GetX(x.ctx, cardID27(t, out["reviewId"]))
	require.Equal(t, docket.RevisionID, row.RevisionID)
	require.Equal(t, "card", x.db.Client.HcmRevision.GetX(x.ctx, row.RevisionID).FormKey)
	// 办理稿表单带三项卡面比对引用，密封值与照片同属该换卡原单。
	var form map[string]any
	require.NoError(t, json.Unmarshal(x.db.Client.HcmPerDocket.GetX(x.ctx, docket.ID).Form, &form))
	require.NotEmpty(t, form["card"])
	comparisons, ok := form["comparisons"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, comparisons, "CARD_BANK")
	require.Contains(t, comparisons, "CARD_NUMBER")
	require.Contains(t, comparisons, "CARD_HOLDER")
	// 后台扫描认换卡办理稿，只派发卡面三项。
	jobs, _, err := data.ScanRecognitionJobs(viewer.NewSystemViewerContext(t.Context()), x.db.Client,
		data.RecognitionScan{At: time.Now().UTC(), Engine: "synthetic-card", Dockets: 50})
	require.NoError(t, err)
	var fields []string
	for _, j := range jobs {
		if j.Asset == asset.ID && j.Revision == row.RevisionID {
			fields = append(fields, string(j.Field))
		}
	}
	require.ElementsMatch(t, []string{"CARD_BANK", "CARD_NUMBER", "CARD_HOLDER"}, fields)
	// 后台仓储同样认这三项并写回提示，但识别不自动改变待核或原卡。
	store := x.store
	store.Uses = data.UseGuard{Clock: cardUses27{}, Scopes: cardUses27{}.scopes}
	engine := "synthetic-card"
	repo := data.BackgroundRecognition(store, engine, time.Minute)
	for _, j := range jobs {
		if j.Asset != asset.ID || j.Revision != row.RevisionID || j.Engine != engine {
			continue
		}
		lease, err := repo.Claim(viewer.NewSystemViewerContext(t.Context()), j)
		require.NoError(t, err)
		body, err := repo.Photo(viewer.NewSystemViewerContext(t.Context()), lease)
		require.NoError(t, err)
		require.NotEmpty(t, body)
		text := "0000123412341234"
		if j.Field == per.CardBank {
			text = "工商银行"
		}
		if j.Field == per.CardHolder {
			text = x.db.Client.HcmPerPerson.GetX(x.ctx, one.PersonID).DisplayName
		}
		_, err = repo.Finish(viewer.NewSystemViewerContext(t.Context()), lease, per.Observation{Text: text})
		require.NoError(t, err)
	}
	done := x.db.Client.HcmPerRecognition.Query().Where(m.AssetID(asset.ID), m.EngineVersion(engine), m.State("DONE")).AllX(x.ctx)
	require.Len(t, done, 3)
	require.Equal(t, "PENDING", x.db.Client.HcmPerReview.GetX(x.ctx, row.ID).State)
	require.Equal(t, old.ID, x.cardCurrent27(t, one.PersonID).ID)
	// 另一名 HR 核看原照并采用新卡，原卡只在新卡采用后关闭。
	item := x.cardItem27(t, x.checker, read, out)
	x.viewCard27(t, item, read)
	confirm := cardConfirm27(read, item)
	reply := x.checker.call(t, cardPath27+"confirm", confirm, 200)
	require.Equal(t, "APPLIED", reply["state"])
	x.assertCardAdopted27(t, old, one.PersonID)
}

// TestPER0027CardPhotoReplaceInvalidates 换照片使旧核对立即失效，重新提交后新核对才能采用。
func TestPER0027CardPhotoReplaceInvalidates(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: cardCatalog27})
	one := x.employ0037(t, formalApplicant0037{})
	x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
	old := x.cardCurrent27(t, one.PersonID)
	read := object{"personId": fmt.Sprint(one.PersonID)}
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	first := cardUpload27(t, x.reader, read["personId"].(string), basis["basis"].(string), rand.Text(), 1, draftImage(t))
	out := x.submit27(t, cardSubmitIn27(t, x, one.PersonID, basis, first, rand.Text()), one.PersonID)
	item := x.cardItem27(t, x.checker, read, out)
	x.viewCard27(t, item, read)
	oldReview := cardID27(t, out["reviewId"])
	// 提交后换新照片归入同一换卡草稿，旧待核、来源池和原件立即作废。
	second := cardUpload27(t, x.reader, read["personId"].(string), basis["basis"].(string), rand.Text(), 2, draftImage(t))
	require.Equal(t, cardID27(t, first["caseId"]), cardID27(t, second["caseId"]))
	review := x.db.Client.HcmPerReview.GetX(x.ctx, oldReview)
	require.Equal(t, "INVALID", review.State)
	require.Nil(t, review.ProofID)
	require.Nil(t, review.PhotoState)
	require.NotNil(t, x.db.Client.HcmPerTaskPool.Query().Where(pool.ReviewID(oldReview)).FirstX(x.ctx).ClosedAt)
	oldAsset := x.db.Client.HcmPerAsset.GetX(x.ctx, cardID27(t, first["assetId"]))
	require.NotNil(t, oldAsset.SupersededAt)
	// 旧确认请求不能再采用，旧原照也不再可读。
	require.Equal(t, 409, func() int {
		c, _ := postCard27(x.checker, cardPath27+"confirm", cardConfirm27(read, item))
		return c
	}())
	// 重新提交产生新代待核，核对新原照后才能采用。
	nextIn := cardSubmitIn27(t, x, one.PersonID, basis, second, rand.Text())
	nextOut := x.submit27(t, nextIn, one.PersonID)
	nextReview := x.db.Client.HcmPerReview.GetX(x.ctx, cardID27(t, nextOut["reviewId"]))
	require.NotEqual(t, oldReview, nextReview.ID)
	require.Equal(t, int32(2), nextReview.Generation)
	require.Equal(t, "PENDING", nextReview.State)
	nextItem := x.cardItem27(t, x.checker, read, nextOut)
	x.viewCard27(t, nextItem, read)
	reply := x.checker.call(t, cardPath27+"confirm", cardConfirm27(read, nextItem), 200)
	require.Equal(t, "APPLIED", reply["state"])
	x.assertCardAdopted27(t, old, one.PersonID)
	// 旧照片确实已被替代，当前待核只为新照片。
	newAsset := x.db.Client.HcmPerAsset.GetX(x.ctx, cardID27(t, second["assetId"]))
	require.Nil(t, newAsset.SupersededAt)
	require.Equal(t, int64(2), newAsset.Edition)
}
