package server

import (
	"github.com/go-kratos/kratos/v2/log"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bootstrapAsynq "github.com/tx7do/kratos-bootstrap/transport/asynq"
	asynqServer "github.com/tx7do/kratos-transport/transport/asynq"

	"go-wind-admin/app/admin/service/internal/service"

	appViewer "go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/task"
)

// NewAsynqServer creates a new asynq server.
func NewAsynqServer(
	ctx *bootstrap.Context,
	taskService *service.TaskService,
	deviceFileService *service.DeviceFileService,
	datBackfillService *service.DatBackfillService,
	datSessionBindingService *service.DatSessionBindingService,
	datExportService *service.DatExportService,
	rptReportService *service.RptReportService,
	folVerifyCodeService *service.FolVerifyCodeService,
	folCouponService *service.FolCouponService,
) (*asynqServer.Server, error) {
	cfg := ctx.GetConfig()

	if cfg == nil || cfg.Server == nil || cfg.Server.Asynq == nil {
		return nil, nil
	}

	srv := bootstrapAsynq.NewAsynqServer(
		cfg.Server.Asynq,
		asynqServer.WithEnableKeepAlive(false),
	)

	taskService.RegisterTaskScheduler(srv)
	// 设备文件服务注入调度器（上传成功后投递解析任务）
	deviceFileService.RegisterTaskScheduler(srv)
	// DAT 场次绑定服务注入调度器（绑定即补回填批量投递）
	datSessionBindingService.RegisterTaskScheduler(srv)
	// DAT 导出服务注入调度器（创建任务后投递执行）
	datExportService.RegisterTaskScheduler(srv)
	// RPT 报告服务注入调度器（完成检测自动触发/手动生成投递,计划 805779）
	rptReportService.RegisterTaskScheduler(srv)
	// FOL 核销码 service 注入调度器（预约事务后投递图片生成任务，FOL-R06）
	folVerifyCodeService.RegisterTaskScheduler(srv)
	// FOL 券码 service 注入调度器（发券事务后投递券码图片生成任务，CV-R12）
	folCouponService.RegisterTaskScheduler(srv)

	var err error

	// 注册任务
	if err = asynqServer.RegisterSubscriber(srv, task.BackupTaskType, taskService.AsyncBackup); err != nil {
		log.Error(err)
		return nil, err
	}

	// 注册设备文件解析任务
	if err = asynqServer.RegisterSubscriber(srv, task.DeviceFileParseTaskType, deviceFileService.AsyncParse); err != nil {
		log.Error(err)
		return nil, err
	}

	// 注册 DAT 设备回填任务(文件关联/重解析/绑定补回填触发)
	if err = asynqServer.RegisterSubscriber(srv, task.DatBackfillTaskType, datBackfillService.AsyncBackfill); err != nil {
		log.Error(err)
		return nil, err
	}

	// 注册 DAT 导出任务与产物清理任务
	if err = asynqServer.RegisterSubscriber(srv, task.DatExportTaskType, datExportService.AsyncExport); err != nil {
		log.Error(err)
		return nil, err
	}
	// RPT 报告生成任务(计划 805779 任务 0007)
	if err = asynqServer.RegisterSubscriber(srv, task.RptGenerateTaskType, rptReportService.AsyncGenerate); err != nil {
		log.Error(err)
		return nil, err
	}

	if err = asynqServer.RegisterSubscriber(srv, task.DatExportCleanupTaskType, datExportService.AsyncExportCleanup); err != nil {
		log.Error(err)
		return nil, err
	}
	// 导出产物 30 天清理周期任务(每日 03:00,low 语义由队列权重承担)
	if _, err = srv.NewPeriodicTask("0 3 * * *", task.DatExportCleanupTaskType, &task.DatExportCleanupTaskData{}); err != nil {
		log.Error(err)
		return nil, err
	}

	// 注册 FOL 核销码图片异步生成任务（渲染→MinIO→回写 verify_qr_image_url）
	if err = asynqServer.RegisterSubscriber(srv, task.FolVerifyImageTaskType, folVerifyCodeService.AsyncGenerateImage); err != nil {
		log.Error(err)
		return nil, err
	}

	// 注册 FOL 券码图片异步生成任务（渲染→MinIO→回写 verify_qr_image_url，CV-R12）
	if err = asynqServer.RegisterSubscriber(srv, task.FolCouponImageTaskType, folCouponService.AsyncGenerateCouponImage); err != nil {
		log.Error(err)
		return nil, err
	}

	// 启动所有的任务
	if _, err = taskService.StartAllTask(appViewer.NewSystemViewerContext(ctx.Context()), &emptypb.Empty{}); err != nil {
		log.Error(err)
		return nil, err
	}

	return srv, nil
}
