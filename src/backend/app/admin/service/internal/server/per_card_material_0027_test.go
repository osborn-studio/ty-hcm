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
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

const materialPath27 = "enterprise-personnel-profile/material"

// cardUpload27Input 一次换卡照片上传的公共请求字段。
type cardUpload27Input struct {
	personID, basis, requestID string
	edition                    int64
	raw                        []byte
}

// cardUploadBase27 按 protojson 规范构造分块公共字段，零值字段不写入正文。
func cardUploadBase27(q cardUpload27Input) object {
	sum := sha256.Sum256(q.raw)
	return object{"personId": q.personID, "requestId": q.requestID, "purpose": "CARD", "category": "BANK_CARD", "basis": q.basis,
		"sequence": 1, "edition": fmt.Sprint(q.edition), "extension": "png", "size": fmt.Sprint(len(q.raw)),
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
	uploadBegin27(t, f, base)
	uploadParts27(t, f, base, raw)
	// 最后声明合件并返回正式归单定位。
	return uploadAttach27(t, f, base)
}

// uploadBegin27 首传合法请求必须返回受理进度。
func uploadBegin27(t *testing.T, f *fixture, base object) {
	t.Helper()
	begin := clone27(base)
	begin["phase"] = "BEGIN"
	if code, got := postCard27(f, materialPath27, begin); code != 200 {
		t.Fatalf("材料首传失败 %d %v", code, got)
	}
}

// uploadParts27 按 40 KiB 分块顺序上传全部字节。
func uploadParts27(t *testing.T, f *fixture, base object, raw []byte) {
	t.Helper()
	for ordinal, start := 1, 0; start < len(raw); ordinal, start = ordinal+1, start+40960 {
		end := min(start+40960, len(raw))
		f.uploadPart27(t, base, ordinal, raw[start:end])
	}
}

// uploadPart27 单块回执只确认已接收块数。
func (f *fixture) uploadPart27(t *testing.T, base object, ordinal int, chunk []byte) {
	t.Helper()
	part := clone27(base)
	part["phase"], part["ordinal"] = "PART", ordinal
	part["content"] = base64.StdEncoding.EncodeToString(chunk)
	part["partDigest"] = fmt.Sprintf("%x", sha256.Sum256(chunk))
	code, got := postCard27(f, materialPath27, part)
	if code != 200 || fmt.Sprint(got["received"]) != fmt.Sprint(ordinal) {
		t.Fatalf("材料分块 %d 失败 %d %v", ordinal, code, got)
	}
}

// uploadAttach27 合件成功后返回正式原件、密文定位和回执。
func uploadAttach27(t *testing.T, f *fixture, base object) object {
	t.Helper()
	attach := clone27(base)
	attach["phase"] = "ATTACH"
	code, got := postCard27(f, materialPath27, attach)
	if code != 200 || got["state"] != "ATTACHED" {
		t.Fatalf("材料归单失败 %d %v", code, got)
	}
	return got
}

// cardUpload27 以换卡意图完成分块归单。
func cardUpload27(t *testing.T, f *fixture, q cardUpload27Input) object {
	t.Helper()
	return runMaterialUpload27(t, f, cardUploadBase27(q), q.raw)
}

// cardUses27 隔离库合成识别只核当前原件仍保留，不触发清除。
type cardUses27 struct{}

// Classify 隔离库合成读回一律按仍在保留期处理。
func (cardUses27) Classify(_ context.Context, _ *ent.Tx, uses []data.PurgeUse) (map[data.PurgeUse]data.PurgeDecision, error) {
	out := map[data.PurgeUse]data.PurgeDecision{}
	for _, u := range uses {
		out[u] = data.PurgeKeep
	}
	return out, nil
}

// scopes 证卡与附件按单人已核证件范围返回。
func (cardUses27) scopes(_ context.Context, _ *ent.Tx, links []data.SecretLink) (map[data.SecretLink]per.PurgeScope, error) {
	out := map[data.SecretLink]per.PurgeScope{}
	for _, k := range links {
		out[k] = per.PurgeScope{Certificate: true}
	}
	return out, nil
}

// cardCase27 换卡照片上传用例的已建人员、授权和预取依据。
type cardCase27 struct {
	x          *formal0037
	person     int64
	old        *ent.HcmPerProfile
	read       object
	basis      object
	makerGrant object // 提交人授权凭据
	checkGrant object // 撤回核对权的凭据
}

// newCardCase27 建立两名在职公司、两份独立授权和一次换卡预取。
func newCardCase27(t *testing.T) cardCase27 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: cardCatalog27})
	one := x.employ0037(t, formalApplicant0037{})
	x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
	old := x.cardCurrent27(t, one.PersonID)
	read := object{"personId": fmt.Sprint(one.PersonID)}
	maker := perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	grant := perDirect(t, x.fixture, x.account, "card_check")
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	return cardCase27{x: x, person: one.PersonID, old: old, read: read, basis: basis, checkGrant: grant, makerGrant: maker}
}

// TestPER0027CardPhotoUploadHTTP 正式上传后提交、核看并采用，未归单前不建正式原件。
func TestPER0027CardPhotoUploadHTTP(t *testing.T) {
	c := newCardCase27(t)
	upload := c.uploadChecked27(t)
	out, docket := c.submitUploaded27(t, upload)
	// 后台识别写回提示，但不自动改变待核或原卡。
	c.assertRecognition27(t, upload, out, docket)
	// 另一名 HR 核看原照并采用新卡。
	item := c.x.cardItem27(t, c.x.checker, c.read, out)
	c.x.viewCard27(t, item, c.read)
	reply := c.x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, item), 200)
	require.Equal(t, "APPLIED", reply["state"])
	c.x.assertCardAdopted27(t, c.old, c.person)
}

// uploadInput27 组装换卡照片的稳定请求字段。
func (c cardCase27) uploadInput27(edition int64, raw []byte) cardUpload27Input {
	return cardUpload27Input{personID: c.read["personId"].(string), basis: c.basis["basis"].(string), requestID: rand.Text(), edition: edition, raw: raw}
}

// uploadCard27 以当前用例身份完成一次换卡照片分块归单。
func (c cardCase27) uploadCard27(t *testing.T, edition int64, raw []byte) object {
	t.Helper()
	return cardUpload27(t, c.x.reader, c.uploadInput27(edition, raw))
}

// submitBody27 组装引用正式上传原件的换卡提交请求。
func (c cardCase27) submitBody27(upload object) object {
	holder := c.x.db.Client.HcmPerPerson.GetX(c.x.ctx, c.person).DisplayName
	return object{"personId": fmt.Sprint(c.person), "requestId": rand.Text(), "basis": c.basis["basis"], "bank": "工商银行",
		"number": "0000123412341234", "holder": holder, "photoId": fmt.Sprint(upload["assetId"]),
		"photoEdition": fmt.Sprint(upload["assetEdition"]), "reason": "本人换卡"}
}

// uploadChecked27 覆盖越权、参数校验、未归单和错误分块后完成正式上传。
func (c cardCase27) uploadChecked27(t *testing.T) object {
	t.Helper()
	raw := draftImage(t)
	base := cardUploadBase27(c.uploadInput27(1, raw))
	c.rejectUpload27(t, base)
	c.probeUpload27(t, base, raw)
	// 真实分块和归单走同一请求号。
	return c.uploadCard27(t, 1, raw)
}

// rejectUpload27 无换卡权限、扩展名或槽位不符都在首传前拒绝。
func (c cardCase27) rejectUpload27(t *testing.T, base object) {
	t.Helper()
	bad := clone27(base)
	bad["phase"] = "BEGIN"
	require.Equal(t, 403, func() int { code, _ := postCard27(c.x.checker, materialPath27, bad); return code }())
	// 扩展名与槽位在进入上传仓储前拒收。
	bad["extension"] = "gif"
	require.Equal(t, 400, func() int { code, _ := postCard27(c.x.reader, materialPath27, bad); return code }())
	bad = clone27(base)
	bad["phase"], bad["category"] = "BEGIN", "PROOF"
	require.Equal(t, 400, func() int { code, _ := postCard27(c.x.reader, materialPath27, bad); return code }())
}

// probeUpload27 首传未归单不得建正式原件，错误分块摘要被拒后可继续。
func (c cardCase27) probeUpload27(t *testing.T, base object, raw []byte) {
	t.Helper()
	before := c.x.db.Client.HcmPerAsset.Query().CountX(c.x.ctx)
	// 首传只登记临时上传，不产生正式原件。
	begin := clone27(base)
	begin["phase"] = "BEGIN"
	require.Equal(t, 200, func() int { code, _ := postCard27(c.x.reader, materialPath27, begin); return code }())
	require.Equal(t, before, c.x.db.Client.HcmPerAsset.Query().CountX(c.x.ctx))
	// 错误分块摘要在落盘前被拒。
	part := clone27(base)
	part["phase"], part["ordinal"] = "PART", 1
	part["content"], part["partDigest"] = base64.StdEncoding.EncodeToString(raw[:40960]), fmt.Sprintf("%x", sha256.Sum256([]byte("wrong")))
	require.Equal(t, 400, func() int { code, _ := postCard27(c.x.reader, materialPath27, part); return code }())
	require.Equal(t, before, c.x.db.Client.HcmPerAsset.Query().CountX(c.x.ctx))
}

// submitUploaded27 提交引用正式上传原件并核对归单来源单据和识别依据。
func (c cardCase27) submitUploaded27(t *testing.T, upload object) (object, *ent.HcmPerDocket) {
	t.Helper()
	asset, docket := c.assertUploaded27(t, upload)
	out := c.x.submit27(t, c.submitBody27(upload), c.person)
	require.Equal(t, "PENDING", out["state"])
	require.Equal(t, "1", fmt.Sprint(out["generation"]))
	row := c.x.db.Client.HcmPerReview.GetX(c.x.ctx, cardID27(t, out["reviewId"]))
	require.Equal(t, docket.RevisionID, row.RevisionID)
	require.Equal(t, "card", c.x.db.Client.HcmRevision.GetX(c.x.ctx, row.RevisionID).FormKey)
	c.assertCardForm27(t, row, asset.ID)
	return out, docket
}

// assertUploaded27 原件、来源换卡原单和密文用途都指向本人和同一草稿。
func (c cardCase27) assertUploaded27(t *testing.T, upload object) (*ent.HcmPerAsset, *ent.HcmPerDocket) {
	t.Helper()
	require.Equal(t, "ATTACHED", upload["state"])
	require.NotEmpty(t, upload["caseId"])
	require.NotEmpty(t, upload["revisionId"])
	require.NotEmpty(t, upload["secretUid"])
	asset := c.x.db.Client.HcmPerAsset.GetX(c.x.ctx, cardID27(t, upload["assetId"]))
	require.Equal(t, "BANK_CARD", asset.Category)
	require.Equal(t, int64(1), asset.Edition)
	require.Nil(t, asset.SupersededAt)
	// 来源单据必须是本人待核换卡草稿。
	docket := c.x.db.Client.HcmPerDocket.Query().Where(dk.CaseID(cardID27(t, upload["caseId"]))).OnlyX(c.x.ctx)
	require.Equal(t, "CARD", docket.Kind)
	require.Equal(t, "CARD", docket.Stage)
	require.Equal(t, c.person, *docket.PersonID)
	c.assertCardWork27(t, docket)
	return asset, docket
}

// assertCardWork27 双公司办理时，原件须由已核准的同一公司工作计期。
func (c cardCase27) assertCardWork27(t *testing.T, d *ent.HcmPerDocket) {
	t.Helper()
	require.NotNil(t, d.EmploymentID)
	job := c.x.db.Client.HcmPerEmployment.GetX(c.x.ctx, *d.EmploymentID)
	require.Equal(t, c.person, job.PersonID)
	require.Equal(t, d.CompanyKey, job.EmployerKey)
}

// assertCardForm27 办理稿表单带三项卡面比对引用，不复制卡号原文。
func (c cardCase27) assertCardForm27(t *testing.T, row *ent.HcmPerReview, asset int64) {
	t.Helper()
	var form map[string]any
	require.NoError(t, json.Unmarshal(c.x.db.Client.HcmPerDocket.Query().Where(dk.RevisionID(row.RevisionID)).OnlyX(c.x.ctx).Form, &form))
	require.Contains(t, fmt.Sprint(form["card"]), fmt.Sprint(asset))
	comparisons, ok := form["comparisons"].(map[string]any)
	require.True(t, ok)
	// 卡面三项均指向同一原件和本次密文引用。
	require.Contains(t, comparisons, "CARD_BANK")
	require.Contains(t, comparisons, "CARD_NUMBER")
	require.Contains(t, comparisons, "CARD_HOLDER")
	require.NotContains(t, fmt.Sprint(form), "0000123412341234")
}

// assertRecognition27 后台扫描认换卡单并写回三项提示，核对仍由 HR 决定。
func (c cardCase27) assertRecognition27(t *testing.T, upload, out object, docket *ent.HcmPerDocket) {
	t.Helper()
	assetID := cardID27(t, upload["assetId"])
	jobs := cardJobs27(t, c.x, assetID, docket.RevisionID)
	fields := make([]string, 0, len(jobs))
	for _, j := range jobs {
		fields = append(fields, string(j.Field))
	}
	require.ElementsMatch(t, []string{"CARD_BANK", "CARD_NUMBER", "CARD_HOLDER"}, fields)
	c.runCardJobs27(t, jobs, assetID, out)
}

// cardJobs27 只读派发当前换卡原件的三项卡面任务。
func cardJobs27(t *testing.T, x *formal0037, asset, revision int64) []per.PhotoRequest {
	t.Helper()
	jobs, _, err := data.ScanRecognitionJobs(viewer.NewSystemViewerContext(t.Context()), x.db.Client,
		data.RecognitionScan{At: time.Now().UTC(), Engine: "synthetic-card", Dockets: 50})
	require.NoError(t, err)
	out := make([]per.PhotoRequest, 0, 3)
	for _, j := range jobs {
		if j.Asset == asset && j.Revision == revision {
			out = append(out, j)
		}
	}
	return out
}

// runCardJobs27 经后台仓储取图写回，核对结果只是提示。
func (c cardCase27) runCardJobs27(t *testing.T, jobs []per.PhotoRequest, asset int64, out object) {
	t.Helper()
	store := c.x.store
	store.Uses = data.UseGuard{Clock: cardUses27{}, Scopes: cardUses27{}.scopes}
	engine := "synthetic-card"
	repo := data.BackgroundRecognition(store, engine, time.Minute)
	for _, j := range jobs {
		c.finishCardJob27(t, repo, j)
	}
	// 三项提示已写回，但待核和原卡都没有自动变化。
	done := c.x.db.Client.HcmPerRecognition.Query().Where(m.AssetID(asset), m.EngineVersion(engine), m.State("DONE")).AllX(c.x.ctx)
	require.Len(t, done, 3)
	require.Equal(t, "PENDING", c.x.db.Client.HcmPerReview.GetX(c.x.ctx, cardID27(t, out["reviewId"])).State)
	require.Equal(t, c.old.ID, c.x.cardCurrent27(t, c.person).ID)
}

// finishCardJob27 模拟本机引擎按当前比对值返回一项观察。
func (c cardCase27) finishCardJob27(t *testing.T, repo data.RecognitionRepo, j per.PhotoRequest) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	lease, err := repo.Claim(ctx, j)
	require.NoError(t, err)
	body, err := repo.Photo(ctx, lease)
	require.NoError(t, err)
	require.NotEmpty(t, body)
	// 引擎原文只按当前字段取对照值，不发送给业务页面。
	text := "0000123412341234"
	if j.Field == per.CardBank {
		text = "工商银行"
	}
	if j.Field == per.CardHolder {
		text = c.x.db.Client.HcmPerPerson.GetX(c.x.ctx, c.person).DisplayName
	}
	_, err = repo.Finish(ctx, lease, per.Observation{Text: text})
	require.NoError(t, err)
}

// TestPER0027CardPhotoReplaceInvalidates 换照片使旧核对立即失效，重新提交后新核对才能采用。
func TestPER0027CardPhotoReplaceInvalidates(t *testing.T) {
	c := newCardCase27(t)
	first, out := c.firstCard27(t)
	item := c.x.cardItem27(t, c.x.checker, c.read, out)
	c.x.viewCard27(t, item, c.read)
	// 提交后换新照片归入同一换卡草稿，旧核对立即作废。
	second := c.replaceCard27(t, first)
	oldReview := cardID27(t, out["reviewId"])
	c.assertReplacementVoided27(t, oldReview, first, item)
	// 重新提交产生新代待核，核对新原照后才能采用。
	next := c.resubmitReplaced27(t, oldReview, second)
	c.viewAndAdoptReplaced27(t, next, second)
}

// firstCard27 完成首张新卡照片上传、提交和原照核对查看。
func (c cardCase27) firstCard27(t *testing.T) (object, object) {
	t.Helper()
	first := c.uploadCard27(t, 1, draftImage(t))
	out := c.x.submit27(t, c.submitBody27(first), c.person)
	item := c.x.cardItem27(t, c.x.checker, c.read, out)
	c.x.viewCard27(t, item, c.read)
	return first, out
}

// replaceCard27 以第二版照片覆盖同一换卡草稿并返回归单回执。
func (c cardCase27) replaceCard27(t *testing.T, first object) object {
	t.Helper()
	second := c.uploadCard27(t, 2, draftImage(t))
	require.Equal(t, cardID27(t, first["caseId"]), cardID27(t, second["caseId"]))
	return second
}

// assertReplacementVoided27 旧待核、来源池和旧原件立即失效，旧确认不能再采用。
func (c cardCase27) assertReplacementVoided27(t *testing.T, oldReview int64, first, item object) {
	t.Helper()
	review := c.x.db.Client.HcmPerReview.GetX(c.x.ctx, oldReview)
	require.Equal(t, "INVALID", review.State)
	require.Nil(t, review.ProofID)
	require.Nil(t, review.PhotoState)
	require.NotNil(t, c.x.db.Client.HcmPerTaskPool.Query().Where(pool.ReviewID(oldReview)).FirstX(c.x.ctx).ClosedAt)
	require.NotNil(t, c.x.db.Client.HcmPerAsset.GetX(c.x.ctx, cardID27(t, first["assetId"])).SupersededAt)
	// 旧确认请求不能再采用。
	require.Equal(t, 409, func() int {
		code, _ := postCard27(c.x.checker, cardPath27+"confirm", cardConfirm27(c.read, item))
		return code
	}())
}

// resubmitReplaced27 换照后重新提交只开新代待核，不改用旧核对。
func (c cardCase27) resubmitReplaced27(t *testing.T, oldReview int64, second object) object {
	t.Helper()
	next := c.x.submit27(t, c.submitBody27(second), c.person)
	row := c.x.db.Client.HcmPerReview.GetX(c.x.ctx, cardID27(t, next["reviewId"]))
	require.NotEqual(t, oldReview, row.ID)
	require.Equal(t, int32(2), row.Generation)
	require.Equal(t, "PENDING", row.State)
	return next
}

// viewAndAdoptReplaced27 核对新原照后确认采用，第二版原件成为当前来源。
func (c cardCase27) viewAndAdoptReplaced27(t *testing.T, next, second object) {
	t.Helper()
	item := c.x.cardItem27(t, c.x.checker, c.read, next)
	c.x.viewCard27(t, item, c.read)
	reply := c.x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, item), 200)
	require.Equal(t, "APPLIED", reply["state"])
	c.x.assertCardAdopted27(t, c.old, c.person)
	// 新照片未被替代，仍是第二版。
	asset := c.x.db.Client.HcmPerAsset.GetX(c.x.ctx, cardID27(t, second["assetId"]))
	require.Nil(t, asset.SupersededAt)
	require.Equal(t, int64(2), asset.Edition)
}

// TestPER0027RecognitionRevoked 领取后撤掉换卡权限，后台不得继续取图或写回。
func TestPER0027RecognitionRevoked(t *testing.T) {
	c := newCardCase27(t)
	upload := c.uploadCard27(t, 1, draftImage(t))
	_, doc := c.submitUploaded27(t, upload)
	jobs := cardJobs27(t, c.x, cardID27(t, upload["assetId"]), doc.RevisionID)
	require.Len(t, jobs, 3)
	repo := data.BackgroundRecognition(c.x.store, "synthetic-card", time.Minute)
	lease, err := repo.Claim(c.x.ctx, jobs[0])
	require.NoError(t, err)
	// 不能依赖领取当时的旧权限。
	revokeCardGrant27(t, c.x, "maker", cardGrants27{maker: c.makerGrant})
	body, err := repo.Photo(c.x.ctx, lease)
	require.Error(t, err)
	require.Empty(t, body)
	_, err = repo.Finish(c.x.ctx, lease, per.Observation{Text: "错误"})
	require.Error(t, err)
}

// TestPER0027CardWorkerHints 正式后台读取三项，只给核对人差异提示，允许核对后写明说明。
func TestPER0027CardWorkerHints(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	sock := startSyntheticRecognition22(t, normalReplies22())
	worker := service.NewRecognitionWorker(c.x.db.Client, c.x.platform.Materials, service.PaddleOCR(sock.dir, true), time.Minute)
	require.Equal(t, 3, mustRound22(t, worker, c.x.ctx))
	require.Zero(t, mustRound22(t, worker, c.x.ctx))
	// 后台结果只包含逐项状态，不能回传读出的姓名、卡号等原文。
	next := c.x.cardItem27(t, c.x.checker, c.read, item)
	assertCardHints27(t, next)
	c.x.viewCard27(t, next, c.read)
	// 自报一致不能跳过差异说明，核对人解释后可决定采用。
	confirm := cardConfirm27(c.read, next)
	c.x.checker.call(t, cardPath27+"confirm", confirm, 409)
	require.Equal(t, c.old.ID, c.x.cardCurrent27(t, c.person).ID)
	confirm["explanation"] = "已当面核实本人原卡"
	require.Equal(t, "APPLIED", c.x.checker.call(t, cardPath27+"confirm", confirm, 200)["state"])
	c.x.assertCardAdopted27(t, c.old, c.person)
}

// TestPER0027ProfileUploads 经办按资料更正权上传证件和证明，同一证件单复用，姓名单隔离。
func TestPER0027ProfileUploads(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	one := x.employ0037(t, formalApplicant0037{})
	perDirect(t, x.fixture, x.maker.User.UserID, "identity_edit")
	raw := draftImage(t)
	base := cardUploadBase27(cardUpload27Input{personID: fmt.Sprint(one.PersonID), requestID: rand.Text(), edition: 1, raw: raw})
	delete(base, "basis")
	base["purpose"], base["category"] = "ID", "ID_BOTH"
	id := runMaterialUpload27(t, x.reader, base, raw)
	require.Equal(t, id, uploadAttach27(t, x.reader, base))
	// 同一资料单的第二槽位与姓名更正的同类槽位互不覆盖。
	base["requestId"], base["category"] = rand.Text(), "PROOF"
	proof := runMaterialUpload27(t, x.reader, base, raw)
	require.Equal(t, id["caseId"], proof["caseId"])
	require.NotEqual(t, id["assetId"], proof["assetId"])
	base["requestId"], base["purpose"] = rand.Text(), "NAME"
	name := runMaterialUpload27(t, x.reader, base, raw)
	require.NotEqual(t, id["caseId"], name["caseId"])
	require.Equal(t, name, uploadAttach27(t, x.reader, base))
}

// assertCardHints27 核对逐项异常，不允许返回识别原文。
func assertCardHints27(t *testing.T, next object) {
	t.Helper()
	hints, ok := next["recognitionHints"].(map[string]any)
	require.True(t, ok)
	require.Len(t, hints, 3)
	require.Equal(t, "DIFFERENCE", hints["CARD_BANK"])
	require.Equal(t, "DIFFERENCE", hints["CARD_HOLDER"])
	require.Equal(t, "BLURRED", hints["CARD_NUMBER"])
	require.NotContains(t, fmt.Sprint(next), "合成银行")
}
