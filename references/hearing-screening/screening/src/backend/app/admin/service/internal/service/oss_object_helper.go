package service

import (
	"bytes"
	"context"
	"io"

	"github.com/minio/minio-go/v7"

	"go-wind-admin/pkg/oss"
)

// 本文件为对象存储读写共享助手(计划 805779 任务 0006):
// DEV 设备文件与 RPT 报告产物共用同一"逻辑桶名 + ResolveBucketObject 降级"约定(GLOBAL 复用红线),
// 单桶模式(阿里云 OSS)下逻辑桶名降级为对象键前缀,多桶模式(自建 MinIO)为恒等映射。

// ossObjectRef 对象定位参数(方法参数 ≤4 约束的参数对象)。
type ossObjectRef struct {
	Bucket      string // 逻辑桶名(落库口径)
	Key         string // 对象键
	ContentType string // 写入时的 MIME(读取不消费)
}

// putOSSObject 写入对象存储(返回底层错误,由调用方按场景转业务错误)。
func putOSSObject(ctx context.Context, mc *oss.MinIOClient, ref ossObjectRef, data []byte) error {
	bucketName, objectName := mc.ResolveBucketObject(ref.Bucket, ref.Key)
	_, err := mc.GetClient().PutObject(ctx, bucketName, objectName,
		bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: ref.ContentType},
	)
	return err
}

// fetchOSSObject 按元数据取回对象原始字节(返回底层错误,由调用方按场景转业务错误)。
func fetchOSSObject(ctx context.Context, mc *oss.MinIOClient, ref ossObjectRef) ([]byte, error) {
	bucketName, objectName := mc.ResolveBucketObject(ref.Bucket, ref.Key)
	obj, err := mc.GetClient().GetObject(ctx, bucketName, objectName, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer obj.Close()
	// 读取失败多为网络/对象缺失,交由调用方按场景处置
	return io.ReadAll(obj)
}
