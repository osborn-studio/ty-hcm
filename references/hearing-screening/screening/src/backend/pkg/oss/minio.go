package oss

import (
	"bytes"
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/tx7do/go-utils/timeutil"
	"github.com/tx7do/go-utils/trans"

	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"

	storageV1 "go-wind-admin/api/gen/go/storage/service/v1"
)

const (
	defaultExpiryTime = time.Minute * 60 // 默认的预签名时间，默认为：1小时

	DefaultContentType = "application/octet-stream"
)

// MinIOClient S3 协议对象存储客户端封装（自建 MinIO 与云 OSS 的 S3 兼容接口通用）
type MinIOClient struct {
	mc         *minio.Client
	conf       *conf.OSS
	log        *log.Helper
	hmacSecret []byte
	// fixedBucket 单桶模式：非空时全部逻辑桶名（images/videos/...）降级为该桶内的对象键前缀。
	// 适配阿里云 OSS 等桶名全局唯一、以桶域名对外的云存储（逻辑桶名注册不到），见 resolveFixedBucket
	fixedBucket string
}

func NewMinIoClient(cfg *conf.Bootstrap, logger log.Logger) *MinIOClient {
	l := log.NewHelper(log.With(logger, "module", "minio/data/admin-service"))
	fixedBucket := resolveFixedBucket(cfg.Oss.Minio)
	if fixedBucket != "" {
		l.Infof("对象存储单桶模式: bucket=%s endpoint=%s", fixedBucket, cfg.Oss.Minio.GetEndpoint())
	}
	return &MinIOClient{
		log:         l,
		conf:        cfg.Oss,
		mc:          newS3Client(cfg.Oss, fixedBucket, l),
		hmacSecret:  staticHMACSecret,
		fixedBucket: fixedBucket,
	}
}

// resolveFixedBucket 识别单桶模式：download_host 形如 "{bucket}.{endpoint}"（桶域名）时返回桶名。
// 自建 MinIO（download_host 为主机:端口，不含桶前缀）返回空串，走原多桶 path-style 逻辑
func resolveFixedBucket(cfg *conf.OSS_MinIO) string {
	if cfg == nil || cfg.GetEndpoint() == "" {
		return ""
	}
	suffix := "." + cfg.GetEndpoint()
	if strings.HasSuffix(cfg.GetDownloadHost(), suffix) {
		return strings.TrimSuffix(cfg.GetDownloadHost(), suffix)
	}
	return ""
}

// newS3Client 构造 S3 协议客户端。
// 单桶模式强制 virtual-hosted 寻址（阿里云 OSS 的 S3 兼容接口不支持 path-style，桶名须置于主机名）
func newS3Client(cfg *conf.OSS, fixedBucket string, l *log.Helper) *minio.Client {
	opts := &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.Minio.GetAccessKey(), cfg.Minio.GetSecretKey(), cfg.Minio.GetToken()),
		Secure: cfg.Minio.GetUseSsl(),
	}
	if fixedBucket != "" {
		opts.BucketLookup = minio.BucketLookupDNS
	}
	mc, err := minio.New(cfg.Minio.GetEndpoint(), opts)
	if err != nil {
		l.Fatalf("failed opening connection to object storage: %v", err)
		return nil
	}
	return mc
}

// ResolveBucketObject 单桶模式下将逻辑桶名降级为对象键前缀；多桶模式原样返回。
// 幂等：入参已是实际桶名（fixedBucket）时不重复加前缀
func (c *MinIOClient) ResolveBucketObject(bucketName, objectName string) (string, string) {
	if c.fixedBucket == "" {
		return bucketName, objectName
	}
	if bucketName == "" || bucketName == c.fixedBucket {
		return c.fixedBucket, objectName
	}
	return c.fixedBucket, strings.Trim(bucketName, "/") + "/" + strings.TrimLeft(objectName, "/")
}

// PublicObjectUrl 组装公开下载地址（不带协议前缀）。
// 单桶模式桶名已含在主机名中，仅拼对象键；多桶模式拼 host/桶/对象
func (c *MinIOClient) PublicObjectUrl(host, bucketName, objectName string) string {
	if c.fixedBucket != "" {
		return strings.TrimRight(host, "/") + "/" + strings.TrimLeft(objectName, "/")
	}
	return JoinObjectUrl(host, bucketName, objectName)
}

// replacePresignHost 预签名/直传地址按配置替换对外主机。
// 单桶模式跳过：桶域名即对外地址，且 V4 签名绑定 Host，改写会使签名失效
func (c *MinIOClient) replacePresignHost(rawURL, host string) string {
	if c.fixedBucket != "" {
		return rawURL
	}
	return ReplaceEndpointHost(rawURL, host, c.conf.Minio.Endpoint)
}

// GetClient returns the underlying MinIO client
func (c *MinIOClient) GetClient() *minio.Client {
	return c.mc
}

// BucketExists Check if the specified bucket exists
func (c *MinIOClient) BucketExists(ctx context.Context, bucketName string) (exists bool, err error) {
	exists, err = c.mc.BucketExists(ctx, bucketName)
	if err != nil {
		c.log.Errorf("Failed to check bucket existence: %v", err)
		return false, storageV1.ErrorInternalServerError("failed to check bucket existence: %s", bucketName)
	}
	return exists, nil
}

// MakeBucket Create a new bucket
func (c *MinIOClient) MakeBucket(ctx context.Context, bucketName string) (err error) {
	err = c.mc.MakeBucket(ctx, bucketName, minio.MakeBucketOptions{})
	if err != nil {
		c.log.Errorf("Failed to create bucket: %v", err)
		return storageV1.ErrorInternalServerError("failed to create bucket: %s", bucketName)
	}
	c.log.Infof("Created bucket: %s", bucketName)

	return nil
}

// EnsureBucketExists Ensure that the specified bucket exists
func (c *MinIOClient) EnsureBucketExists(ctx context.Context, bucketName string) error {
	// 单桶模式：桶由云控制台预建（应用密钥通常无建桶权限），跳过检查与创建
	if c.fixedBucket != "" {
		return nil
	}
	exists, err := c.BucketExists(ctx, bucketName)
	if err != nil {
		return err
	}

	if !exists {
		return c.MakeBucket(ctx, bucketName)
	}

	return nil
}

// GetUploadPresignedUrl 获取上传地址
func (c *MinIOClient) GetUploadPresignedUrl(ctx context.Context, req *storageV1.GetUploadPresignedUrlRequest) (*storageV1.GetUploadPresignedUrlResponse, error) {
	var bucketName string
	if req.BucketName != nil {
		bucketName = req.GetBucketName()
	} else {
		bucketName = ContentTypeToBucketName(req.GetContentType())
	}
	if bucketName == "" {
		bucketName = BucketFiles
	}

	objectName, _ := JoinObjectName(req.GetContentType(), req.FileDirectory, req.FileName)
	// 单桶模式：逻辑桶名降级为对象键前缀
	bucketName, objectName = c.ResolveBucketObject(bucketName, objectName)

	expiry := defaultExpiryTime
	if req.ExpireSeconds != nil {
		expiry = time.Second * time.Duration(req.GetExpireSeconds())
	}

	if err := c.EnsureBucketExists(ctx, bucketName); err != nil {
		return nil, err
	}

	var uploadUrl string
	var downloadUrl string
	var formData map[string]string

	var err error
	var presignedURL *url.URL

	switch req.GetMethod() {
	case storageV1.GetUploadPresignedUrlRequest_Put:
		presignedURL, err = c.mc.PresignedPutObject(ctx, bucketName, objectName, expiry)
		if err != nil {
			c.log.Errorf("Failed to generate presigned PUT policy: %v", err)
			return nil, storageV1.ErrorUploadFailed("failed to generate presigned PUT policy")
		}

		// 预签名上传地址按配置替换为对外上传主机
		uploadUrl = presignedURL.String()
		uploadUrl = c.replacePresignHost(uploadUrl, c.conf.Minio.UploadHost)

		downloadUrl = c.PublicObjectUrl(presignedURL.Host, bucketName, objectName)
		downloadUrl = c.replacePresignHost(downloadUrl, c.conf.Minio.DownloadHost)
		if !strings.HasPrefix(downloadUrl, presignedURL.Scheme) {
			downloadUrl = presignedURL.Scheme + "://" + downloadUrl
		}

	case storageV1.GetUploadPresignedUrlRequest_Post:
		policy := minio.NewPostPolicy()
		_ = policy.SetBucket(bucketName)
		_ = policy.SetKey(objectName)
		_ = policy.SetExpires(time.Now().UTC().Add(expiry))
		_ = policy.SetContentType(req.GetContentType())

		presignedURL, formData, err = c.mc.PresignedPostPolicy(ctx, policy)
		if err != nil {
			c.log.Errorf("Failed to generate presigned POST policy: %v", err)
			return nil, storageV1.ErrorUploadFailed("failed to generate presigned POST policy")
		}

		// 预签名上传地址按配置替换为对外上传主机
		uploadUrl = presignedURL.String()
		uploadUrl = c.replacePresignHost(uploadUrl, c.conf.Minio.UploadHost)

		downloadUrl = c.PublicObjectUrl(presignedURL.Host, bucketName, objectName)
		downloadUrl = c.replacePresignHost(downloadUrl, c.conf.Minio.DownloadHost)
		if !strings.HasPrefix(downloadUrl, presignedURL.Scheme) {
			downloadUrl = presignedURL.Scheme + "://" + downloadUrl
		}
	}

	return &storageV1.GetUploadPresignedUrlResponse{
		UploadUrl:   uploadUrl,
		DownloadUrl: downloadUrl,
		ObjectName:  objectName,
		BucketName:  trans.Ptr(bucketName),
		FormData:    formData,
	}, nil
}

// ListFile 获取文件夹下面的文件列表
func (c *MinIOClient) ListFile(ctx context.Context, req *storageV1.ListOssFileRequest) (*storageV1.ListOssFileResponse, error) {
	resp := &storageV1.ListOssFileResponse{
		Files: make([]string, 0),
	}
	// 单桶模式：逻辑桶名降级为对象键前缀（folder 随之前移）
	bucketName, folder := c.ResolveBucketObject(req.GetBucketName(), req.GetFolder())
	for object := range c.mc.ListObjects(ctx,
		bucketName,
		minio.ListObjectsOptions{
			Prefix:    folder,
			Recursive: req.GetRecursive(),
		},
	) {
		//fmt.Printf("%+v\n", object)
		resp.Files = append(resp.Files, object.Key)
	}
	return resp, nil
}

// DeleteFile 删除一个文件
func (c *MinIOClient) DeleteFile(ctx context.Context, bucketName, objectName string) error {
	if bucketName == "" {
		return storageV1.ErrorBadRequest("bucket name is required")
	}
	if objectName == "" {
		return storageV1.ErrorBadRequest("object name is required")
	}

	// 单桶模式：逻辑桶名降级为对象键前缀
	bucketName, objectName = c.ResolveBucketObject(bucketName, objectName)
	err := c.mc.RemoveObject(ctx, bucketName, objectName, minio.RemoveObjectOptions{})
	if err != nil {
		c.log.Errorf("Failed to delete file: %v", err)
		return storageV1.ErrorDeleteFailed("failed to delete file")
	}

	return nil
}

// UploadFile 上传文件
func (c *MinIOClient) UploadFile(
	ctx context.Context,
	bucketName string, objectName string,
	mimeType string,
	fileContent []byte,
) (minio.UploadInfo, string, string, error) {
	if len(fileContent) == 0 {
		c.log.Errorf("empty fileContent data")
		return minio.UploadInfo{}, "", "", storageV1.ErrorUploadFailed("empty fileContent data")
	}

	if bucketName == "" {
		bucketName = BucketFiles
	}

	var ext string
	if mimeType == "" {
		mimeType, ext = DetectFileType(fileContent)
	}
	if ext == "" {
		ext = ContentTypeToFileExtension(mimeType)
		//ext = ".bin"
	}

	// 未指定对象名时按内容类型推导桶名并生成对象名
	if objectName == "" {
		bucketName = ContentTypeToBucketName(mimeType)
		objectName = GenerateObjectName("", fileContent, ext, GenerateFileNameTypeUUID)
	}
	if mimeType == "" {
		mimeType = DefaultContentType
	}

	// 单桶模式：逻辑桶名降级为对象键前缀
	bucketName, objectName = c.ResolveBucketObject(bucketName, objectName)

	if err := c.EnsureBucketExists(ctx, bucketName); err != nil {
		return minio.UploadInfo{}, "", "", err
	}

	reader := bytes.NewReader(fileContent)
	if reader == nil {
		c.log.Errorf("invalid fileContent data")
		return minio.UploadInfo{}, "", "", storageV1.ErrorUploadFailed("invalid fileContent data")
	}

	info, err := c.mc.PutObject(
		ctx,
		bucketName, objectName,
		reader, reader.Size(),
		minio.PutObjectOptions{
			ContentType: mimeType,
		},
	)
	if err != nil {
		c.log.Errorf("failed to upload fileContent: %v", err)
		return info, "", "", storageV1.ErrorUploadFailed("failed to upload fileContent")
	}

	// 下载地址补全协议前缀（浏览器直用，无前缀会被解析为相对路径）
	// 单桶模式 download_host 即桶域名，不再拼桶名路径段
	downloadUrl := EnsureSchemeURL(
		c.PublicObjectUrl(c.conf.Minio.DownloadHost, bucketName, objectName),
		c.conf.Minio.GetUseSsl(),
	)
	storagePath := JoinObjectUrl("", bucketName, objectName)

	return info, storagePath, downloadUrl, nil
}

// getDownloadUrlWithStorageObjectDirect 直接获取文件内容
func (c *MinIOClient) getDownloadUrlWithStorageObjectDirect(ctx context.Context, req *storageV1.GetDownloadInfoRequest) (*storageV1.GetDownloadInfoResponse, error) {
	opts := minio.GetObjectOptions{}

	SetDownloadRange(&opts, req.RangeStart, req.RangeEnd)

	// 单桶模式：逻辑桶名降级为对象键前缀
	bucketName, objectName := c.ResolveBucketObject(
		req.GetStorageObject().GetBucketName(),
		req.GetStorageObject().GetObjectName(),
	)
	object, err := c.mc.GetObject(ctx, bucketName, objectName, opts)
	if err != nil {
		c.log.Errorf("failed to get object: %v", err)
		return nil, storageV1.ErrorDownloadFailed("failed to get object")
	}

	buf := new(bytes.Buffer)
	if _, err = buf.ReadFrom(object); err != nil {
		c.log.Errorf("failed to read object: %v", err)
		return nil, storageV1.ErrorDownloadFailed("failed to read object")
	}

	st, err := object.Stat()
	if err != nil {
		c.log.Errorf("failed to stat object: %v", err)
		return nil, storageV1.ErrorDownloadFailed("failed to stat object")
	}

	resp := &storageV1.GetDownloadInfoResponse{
		Content: &storageV1.GetDownloadInfoResponse_File{
			File: buf.Bytes(),
		},
	}

	if req.GetAcceptMime() != "" {
		resp.Mime = req.GetAcceptMime()
	} else {
		resp.Mime = st.ContentType
	}
	if resp.GetMime() == "" {
		resp.Mime = DefaultContentType
	}

	resp.Checksum = st.ChecksumSHA256
	resp.SourceFileName = st.Key
	resp.Size = st.Size
	resp.UpdatedAt = timeutil.TimeToTimestamppb(&st.LastModified)

	return resp, nil
}

// getDownloadUrlWithStorageObjectPresigned 获取预签名下载地址
func (c *MinIOClient) getDownloadUrlWithStorageObjectPresigned(ctx context.Context, req *storageV1.GetDownloadInfoRequest) (*storageV1.GetDownloadInfoResponse, error) {
	expires := defaultExpiryTime
	if req.PresignExpireSeconds != nil {
		expires = time.Second * time.Duration(req.GetPresignExpireSeconds())
	}
	// 单桶模式：逻辑桶名降级为对象键前缀
	bucketName, objectName := c.ResolveBucketObject(
		req.GetStorageObject().GetBucketName(),
		req.GetStorageObject().GetObjectName(),
	)
	presignedURL, err := c.mc.PresignedGetObject(ctx, bucketName, objectName, expires, nil)
	if err != nil {
		c.log.Errorf("Failed to generate presigned URL: %v", err)
		return nil, storageV1.ErrorDownloadFailed("failed to generate presigned URL")
	}

	downloadUrl := presignedURL.String()
	downloadUrl = c.replacePresignHost(downloadUrl, c.conf.Minio.DownloadHost)
	if !strings.HasPrefix(downloadUrl, presignedURL.Scheme) {
		downloadUrl = presignedURL.Scheme + "://" + downloadUrl
	}

	return &storageV1.GetDownloadInfoResponse{
		Content: &storageV1.GetDownloadInfoResponse_DownloadUrl{
			DownloadUrl: downloadUrl,
		},
	}, nil
}

// GetDownloadUrl 获取下载地址
func (c *MinIOClient) GetDownloadUrl(ctx context.Context, req *storageV1.GetDownloadInfoRequest) (*storageV1.GetDownloadInfoResponse, error) {
	switch req.Selector.(type) {
	case *storageV1.GetDownloadInfoRequest_StorageObject:
		if req.GetPreferPresignedUrl() {
			return c.getDownloadUrlWithStorageObjectPresigned(ctx, req)
		} else {
			return c.getDownloadUrlWithStorageObjectDirect(ctx, req)
		}

	case *storageV1.GetDownloadInfoRequest_FileId:
		return nil, storageV1.ErrorNotImplemented("not implemented yet")

	default:
		return nil, storageV1.ErrorBadRequest("invalid selector")
	}
}

// downloadFileWithStorageObjectDirect 直接获取文件内容
func (c *MinIOClient) downloadFileWithStorageObjectDirect(ctx context.Context, req *storageV1.DownloadFileRequest) (*storageV1.DownloadFileResponse, error) {
	opts := minio.GetObjectOptions{}

	SetDownloadRange(&opts, req.RangeStart, req.RangeEnd)

	// 单桶模式：逻辑桶名降级为对象键前缀
	bucketName, objectName := c.ResolveBucketObject(
		req.GetStorageObject().GetBucketName(),
		req.GetStorageObject().GetObjectName(),
	)
	object, err := c.mc.GetObject(ctx, bucketName, objectName, opts)
	if err != nil {
		c.log.Errorf("Failed to get object: %v", err)
		return nil, storageV1.ErrorDownloadFailed("failed to get object")
	}

	buf := new(bytes.Buffer)
	_, err = buf.ReadFrom(object)
	if err != nil {
		c.log.Errorf("Failed to read object: %v", err)
		return nil, storageV1.ErrorDownloadFailed("failed to read object")
	}

	resp := &storageV1.DownloadFileResponse{
		Content: &storageV1.DownloadFileResponse_File{
			File: buf.Bytes(),
		},
	}

	st, err := object.Stat()
	if err != nil {
		c.log.Errorf("Failed to stat object: %v", err)
		return nil, storageV1.ErrorDownloadFailed("failed to stat object")
	}

	if req.GetAcceptMime() != "" {
		resp.Mime = req.GetAcceptMime()
	} else {
		resp.Mime = st.ContentType
	}
	if resp.GetMime() == "" {
		resp.Mime = DefaultContentType
	}

	resp.Checksum = st.ChecksumSHA256
	resp.SourceFileName = st.Key
	resp.Size = st.Size
	resp.UpdatedAt = timeutil.TimeToTimestamppb(&st.LastModified)

	return resp, nil
}

// downloadFileWithStorageObjectPresigned 获取预签名下载地址
func (c *MinIOClient) downloadFileWithStorageObjectPresigned(ctx context.Context, req *storageV1.DownloadFileRequest) (*storageV1.DownloadFileResponse, error) {
	expires := defaultExpiryTime
	if req.PresignExpireSeconds != nil {
		expires = time.Second * time.Duration(req.GetPresignExpireSeconds())
	}
	// 单桶模式：逻辑桶名降级为对象键前缀
	bucketName, objectName := c.ResolveBucketObject(
		req.GetStorageObject().GetBucketName(),
		req.GetStorageObject().GetObjectName(),
	)
	presignedURL, err := c.mc.PresignedGetObject(ctx, bucketName, objectName, expires, nil)
	if err != nil {
		c.log.Errorf("Failed to generate presigned URL: %v", err)
		return nil, storageV1.ErrorDownloadFailed("failed to generate presigned URL")
	}

	downloadUrl := presignedURL.String()
	downloadUrl = c.replacePresignHost(downloadUrl, c.conf.Minio.DownloadHost)
	if !strings.HasPrefix(downloadUrl, presignedURL.Scheme) {
		downloadUrl = presignedURL.Scheme + "://" + downloadUrl
	}

	return &storageV1.DownloadFileResponse{
		Content: &storageV1.DownloadFileResponse_DownloadUrl{
			DownloadUrl: downloadUrl,
		},
	}, nil
}

// DownloadFile 下载文件
func (c *MinIOClient) DownloadFile(ctx context.Context, req *storageV1.DownloadFileRequest) (*storageV1.DownloadFileResponse, error) {
	switch req.Selector.(type) {
	case *storageV1.DownloadFileRequest_StorageObject:
		if req.GetPreferPresignedUrl() {
			return c.downloadFileWithStorageObjectPresigned(ctx, req)
		} else {
			return c.downloadFileWithStorageObjectDirect(ctx, req)
		}

	case *storageV1.DownloadFileRequest_FileId:
		return nil, storageV1.ErrorNotImplemented("not implemented yet")

	default:
		return nil, storageV1.ErrorBadRequest("invalid selector")
	}
}
