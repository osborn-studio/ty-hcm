/**
 * ApiClient 单例
 *
 * 生成的代码提供了独立的 Service Client 工厂函数（如 createDoctorServiceClient），
 * 本文件将这些独立的 Service Client 组合为统一的 ApiClient，
 * 并将 requestApi（基于 axios 的 RequestClient）适配为传输层，
 * 保留 token 注入、错误拦截、自动刷新等全部已有逻辑。
 */

// 导入所有 Service Client 工厂和类型
import {
  type ActivityService,
  type AdminPortalService,
  type ApiAuditLogService,
  type ApiService,
  type AuthenticationService,
  type ClientTransport,
  createActivityServiceClient,
  createAdminPortalServiceClient,
  createApiAuditLogServiceClient,
  createApiServiceClient,
  createAuthenticationServiceClient,
  createDataAccessAuditLogServiceClient,
  createDatExportServiceClient,
  createDatSessionBindingServiceClient,
  createDatSubjectServiceClient,
  createDatTestResultServiceClient,
  createDeviceFileServiceClient,
  createDictEntryServiceClient,
  createDictTypeServiceClient,
  createDoctorServiceClient,
  createFileServiceClient,
  createFileTransferServiceClient,
  // FOL 回访预约 / RPT 检测报告 / VER 门店核销 / STO 门店用户（补齐注册，缺失会导致对应页面调用 undefined）
  createFollowUpServiceClient,
  createHomeServiceClient,
  createInternalMessageCategoryServiceClient,
  createInternalMessageRecipientServiceClient,
  createInternalMessageServiceClient,
  createLanguageServiceClient,
  createLoginAuditLogServiceClient,
  createLoginPolicyServiceClient,
  createMenuServiceClient,
  createOperationAuditLogServiceClient,
  createOrgUnitServiceClient,
  createPermissionAuditLogServiceClient,
  createPermissionGroupServiceClient,
  createPermissionServiceClient,
  createPolicyEvaluationLogServiceClient,
  createPositionServiceClient,
  createProblemServiceClient,
  createProblemTagServiceClient,
  createQuestionnaireServiceClient,
  createRoleServiceClient,
  createRptReportServiceClient,
  createStoreServiceClient,
  createStoreStaffServiceClient,
  createStoreUserServiceClient,
  createTaskServiceClient,
  createTenantServiceClient,
  createTstTestComboServiceClient,
  createTstTestItemServiceClient,
  createTstTestTypeServiceClient,
  createUserProfileServiceClient,
  createUserServiceClient,
  createVerificationServiceClient,
  type DataAccessAuditLogService,
  type DatExportService,
  type DatSessionBindingService,
  type DatSubjectService,
  type DatTestResultService,
  type DeviceFileService,
  type DictEntryService,
  type DictTypeService,
  type DoctorService,
  type FileService,
  type FileTransferService,
  type FollowUpService,
  type HomeService,
  type InternalMessageCategoryService,
  type InternalMessageRecipientService,
  type InternalMessageService,
  type LanguageService,
  type LoginAuditLogService,
  type LoginPolicyService,
  type MenuService,
  type OperationAuditLogService,
  type OrgUnitService,
  type PermissionAuditLogService,
  type PermissionGroupService,
  type PermissionService,
  type PolicyEvaluationLogService,
  type PositionService,
  type ProblemService,
  type ProblemTagService,
  type QuestionnaireService,
  type RoleService,
  type RptReportService,
  type StoreService,
  type StoreStaffService,
  type StoreUserService,
  type TaskService,
  type TenantService,
  type TstTestComboService,
  type TstTestItemService,
  type TstTestTypeService,
  type UserProfileService,
  type UserService,
  type VerificationService,
} from '#/api/generated/admin/service/v1';
import { requestApi } from '#/transport/rest';

// 传输层契约直接复用生成代码导出的 ClientTransport（对象式 unary/serverStream/duplexStream），
// 不再在本文件重复声明——重复声明曾导致与生成物签名漂移（HomeService 首页看板 100% 加载失败）。

/**
 * 统一的 API Client
 * 暴露所有需要的 Service Client
 */
export interface ApiClient {
  activityService: ActivityService;
  adminPortalService: AdminPortalService;
  apiAuditLogService: ApiAuditLogService;
  apiService: ApiService;
  authenticationService: AuthenticationService;
  datExportService: DatExportService;
  datSessionBindingService: DatSessionBindingService;
  datSubjectService: DatSubjectService;
  datTestResultService: DatTestResultService;
  dataAccessAuditLogService: DataAccessAuditLogService;
  deviceFileService: DeviceFileService;
  dictEntryService: DictEntryService;
  dictTypeService: DictTypeService;
  doctorService: DoctorService;
  fileService: FileService;
  fileTransferService: FileTransferService;
  homeService: HomeService;
  internalMessageCategoryService: InternalMessageCategoryService;
  internalMessageRecipientService: InternalMessageRecipientService;
  internalMessageService: InternalMessageService;
  languageService: LanguageService;
  loginAuditLogService: LoginAuditLogService;
  loginPolicyService: LoginPolicyService;
  menuService: MenuService;
  operationAuditLogService: OperationAuditLogService;
  orgUnitService: OrgUnitService;
  permissionAuditLogService: PermissionAuditLogService;
  permissionGroupService: PermissionGroupService;
  permissionService: PermissionService;
  policyEvaluationLogService: PolicyEvaluationLogService;
  positionService: PositionService;
  problemService: ProblemService;
  problemTagService: ProblemTagService;
  questionnaireService: QuestionnaireService;
  roleService: RoleService;
  storeService: StoreService;
  // STO 门店员工（独立账号体系，对齐物业端 property_staff 模式）
  storeStaffService: StoreStaffService;
  taskService: TaskService;
  tenantService: TenantService;
  tstTestComboService: TstTestComboService;
  tstTestItemService: TstTestItemService;
  tstTestTypeService: TstTestTypeService;
  userProfileService: UserProfileService;
  userService: UserService;
  // FOL 回访预约（名单/详情/回访/改期/终止/重开/候选门店/核销码/券发放）
  followUpService: FollowUpService;
  // RPT 检测报告（列表/版本历史/生成/汇总/存量分流补偿）
  rptReportService: RptReportService;
  // STO 门店用户（门店-用户绑定，VER 绑定驱动可见性依赖）
  storeUserService: StoreUserService;
  // VER 门店核销（待核销名单/核销/强制核销）
  verificationService: VerificationService;
}

/**
 * 创建统一的 API Client
 * @param transport 传输层实现
 * @returns API Client 实例
 */
function createApiClient(transport: ClientTransport): ApiClient {
  // 延迟初始化所有 Service Client
  let _activityService: ActivityService | undefined;
  let _adminPortalService: AdminPortalService | undefined;
  let _apiAuditLogService: ApiAuditLogService | undefined;
  let _apiService: ApiService | undefined;
  let _authenticationService: AuthenticationService | undefined;
  let _datExportService: DatExportService | undefined;
  let _datSessionBindingService: DatSessionBindingService | undefined;
  let _datSubjectService: DatSubjectService | undefined;
  let _datTestResultService: DatTestResultService | undefined;
  let _dataAccessAuditLogService: DataAccessAuditLogService | undefined;
  let _deviceFileService: DeviceFileService | undefined;
  let _dictEntryService: DictEntryService | undefined;
  let _dictTypeService: DictTypeService | undefined;
  let _doctorService: DoctorService | undefined;
  let _fileService: FileService | undefined;
  let _fileTransferService: FileTransferService | undefined;
  let _homeService: HomeService | undefined;
  let _internalMessageCategoryService:
    | InternalMessageCategoryService
    | undefined;
  let _internalMessageRecipientService:
    | InternalMessageRecipientService
    | undefined;
  let _internalMessageService: InternalMessageService | undefined;
  let _languageService: LanguageService | undefined;
  let _loginAuditLogService: LoginAuditLogService | undefined;
  let _loginPolicyService: LoginPolicyService | undefined;
  let _menuService: MenuService | undefined;
  let _operationAuditLogService: OperationAuditLogService | undefined;
  let _orgUnitService: OrgUnitService | undefined;
  let _permissionAuditLogService: PermissionAuditLogService | undefined;
  let _permissionGroupService: PermissionGroupService | undefined;
  let _permissionService: PermissionService | undefined;
  let _policyEvaluationLogService: PolicyEvaluationLogService | undefined;
  let _positionService: PositionService | undefined;
  let _problemService: ProblemService | undefined;
  let _problemTagService: ProblemTagService | undefined;
  let _questionnaireService: QuestionnaireService | undefined;
  let _roleService: RoleService | undefined;
  let _storeService: StoreService | undefined;
  let _storeStaffService: StoreStaffService | undefined;
  let _taskService: TaskService | undefined;
  let _tenantService: TenantService | undefined;
  let _tstTestComboService: TstTestComboService | undefined;
  let _tstTestItemService: TstTestItemService | undefined;
  let _tstTestTypeService: TstTestTypeService | undefined;
  let _userProfileService: undefined | UserProfileService;
  let _userService: undefined | UserService;
  let _followUpService: FollowUpService | undefined;
  let _rptReportService: RptReportService | undefined;
  let _storeUserService: StoreUserService | undefined;
  let _verificationService: undefined | VerificationService;

  return {
    get activityService() {
      if (!_activityService) {
        _activityService = createActivityServiceClient(transport);
      }
      return _activityService;
    },
    get adminPortalService() {
      if (!_adminPortalService) {
        _adminPortalService = createAdminPortalServiceClient(transport);
      }
      return _adminPortalService;
    },
    get apiAuditLogService() {
      if (!_apiAuditLogService) {
        _apiAuditLogService = createApiAuditLogServiceClient(transport);
      }
      return _apiAuditLogService;
    },
    get apiService() {
      if (!_apiService) {
        _apiService = createApiServiceClient(transport);
      }
      return _apiService;
    },
    get authenticationService() {
      if (!_authenticationService) {
        _authenticationService = createAuthenticationServiceClient(transport);
      }
      return _authenticationService;
    },
    get datExportService() {
      if (!_datExportService) {
        _datExportService = createDatExportServiceClient(transport);
      }
      return _datExportService;
    },
    get datSessionBindingService() {
      if (!_datSessionBindingService) {
        _datSessionBindingService =
          createDatSessionBindingServiceClient(transport);
      }
      return _datSessionBindingService;
    },
    get datSubjectService() {
      if (!_datSubjectService) {
        _datSubjectService = createDatSubjectServiceClient(transport);
      }
      return _datSubjectService;
    },
    get datTestResultService() {
      if (!_datTestResultService) {
        _datTestResultService = createDatTestResultServiceClient(transport);
      }
      return _datTestResultService;
    },
    get dataAccessAuditLogService() {
      if (!_dataAccessAuditLogService) {
        _dataAccessAuditLogService =
          createDataAccessAuditLogServiceClient(transport);
      }
      return _dataAccessAuditLogService;
    },
    get deviceFileService() {
      if (!_deviceFileService) {
        _deviceFileService = createDeviceFileServiceClient(transport);
      }
      return _deviceFileService;
    },
    get dictEntryService() {
      if (!_dictEntryService) {
        _dictEntryService = createDictEntryServiceClient(transport);
      }
      return _dictEntryService;
    },
    get dictTypeService() {
      if (!_dictTypeService) {
        _dictTypeService = createDictTypeServiceClient(transport);
      }
      return _dictTypeService;
    },
    get doctorService() {
      if (!_doctorService) {
        _doctorService = createDoctorServiceClient(transport);
      }
      return _doctorService;
    },
    get fileService() {
      if (!_fileService) {
        _fileService = createFileServiceClient(transport);
      }
      return _fileService;
    },
    get fileTransferService() {
      if (!_fileTransferService) {
        _fileTransferService = createFileTransferServiceClient(transport);
      }
      return _fileTransferService;
    },
    get homeService() {
      if (!_homeService) {
        _homeService = createHomeServiceClient(transport);
      }
      return _homeService;
    },
    get internalMessageCategoryService() {
      if (!_internalMessageCategoryService) {
        _internalMessageCategoryService =
          createInternalMessageCategoryServiceClient(transport);
      }
      return _internalMessageCategoryService;
    },
    get internalMessageRecipientService() {
      if (!_internalMessageRecipientService) {
        _internalMessageRecipientService =
          createInternalMessageRecipientServiceClient(transport);
      }
      return _internalMessageRecipientService;
    },
    get internalMessageService() {
      if (!_internalMessageService) {
        _internalMessageService = createInternalMessageServiceClient(transport);
      }
      return _internalMessageService;
    },
    get languageService() {
      if (!_languageService) {
        _languageService = createLanguageServiceClient(transport);
      }
      return _languageService;
    },
    get loginAuditLogService() {
      if (!_loginAuditLogService) {
        _loginAuditLogService = createLoginAuditLogServiceClient(transport);
      }
      return _loginAuditLogService;
    },
    get loginPolicyService() {
      if (!_loginPolicyService) {
        _loginPolicyService = createLoginPolicyServiceClient(transport);
      }
      return _loginPolicyService;
    },
    get menuService() {
      if (!_menuService) {
        _menuService = createMenuServiceClient(transport);
      }
      return _menuService;
    },
    get operationAuditLogService() {
      if (!_operationAuditLogService) {
        _operationAuditLogService =
          createOperationAuditLogServiceClient(transport);
      }
      return _operationAuditLogService;
    },
    get orgUnitService() {
      if (!_orgUnitService) {
        _orgUnitService = createOrgUnitServiceClient(transport);
      }
      return _orgUnitService;
    },
    get permissionAuditLogService() {
      if (!_permissionAuditLogService) {
        _permissionAuditLogService =
          createPermissionAuditLogServiceClient(transport);
      }
      return _permissionAuditLogService;
    },
    get permissionGroupService() {
      if (!_permissionGroupService) {
        _permissionGroupService = createPermissionGroupServiceClient(transport);
      }
      return _permissionGroupService;
    },
    get permissionService() {
      if (!_permissionService) {
        _permissionService = createPermissionServiceClient(transport);
      }
      return _permissionService;
    },
    get policyEvaluationLogService() {
      if (!_policyEvaluationLogService) {
        _policyEvaluationLogService =
          createPolicyEvaluationLogServiceClient(transport);
      }
      return _policyEvaluationLogService;
    },
    get positionService() {
      if (!_positionService) {
        _positionService = createPositionServiceClient(transport);
      }
      return _positionService;
    },
    get problemService() {
      if (!_problemService) {
        _problemService = createProblemServiceClient(transport);
      }
      return _problemService;
    },
    get problemTagService() {
      if (!_problemTagService) {
        _problemTagService = createProblemTagServiceClient(transport);
      }
      return _problemTagService;
    },
    get questionnaireService() {
      if (!_questionnaireService) {
        _questionnaireService = createQuestionnaireServiceClient(transport);
      }
      return _questionnaireService;
    },
    get roleService() {
      if (!_roleService) {
        _roleService = createRoleServiceClient(transport);
      }
      return _roleService;
    },
    get storeService() {
      if (!_storeService) {
        _storeService = createStoreServiceClient(transport);
      }
      return _storeService;
    },
    get storeStaffService() {
      if (!_storeStaffService) {
        _storeStaffService = createStoreStaffServiceClient(transport);
      }
      return _storeStaffService;
    },
    get taskService() {
      if (!_taskService) {
        _taskService = createTaskServiceClient(transport);
      }
      return _taskService;
    },
    get tenantService() {
      if (!_tenantService) {
        _tenantService = createTenantServiceClient(transport);
      }
      return _tenantService;
    },
    get tstTestComboService() {
      if (!_tstTestComboService) {
        _tstTestComboService = createTstTestComboServiceClient(transport);
      }
      return _tstTestComboService;
    },
    get tstTestItemService() {
      if (!_tstTestItemService) {
        _tstTestItemService = createTstTestItemServiceClient(transport);
      }
      return _tstTestItemService;
    },
    get tstTestTypeService() {
      if (!_tstTestTypeService) {
        _tstTestTypeService = createTstTestTypeServiceClient(transport);
      }
      return _tstTestTypeService;
    },
    get userProfileService() {
      if (!_userProfileService) {
        _userProfileService = createUserProfileServiceClient(transport);
      }
      return _userProfileService;
    },
    get userService() {
      if (!_userService) {
        _userService = createUserServiceClient(transport);
      }
      return _userService;
    },
    get followUpService() {
      if (!_followUpService) {
        _followUpService = createFollowUpServiceClient(transport);
      }
      return _followUpService;
    },
    get rptReportService() {
      if (!_rptReportService) {
        _rptReportService = createRptReportServiceClient(transport);
      }
      return _rptReportService;
    },
    get storeUserService() {
      if (!_storeUserService) {
        _storeUserService = createStoreUserServiceClient(transport);
      }
      return _storeUserService;
    },
    get verificationService() {
      if (!_verificationService) {
        _verificationService = createVerificationServiceClient(transport);
      }
      return _verificationService;
    },
  };
}

// 创建传输层适配器（实现生成代码要求的完整契约 ClientTransport）
const transport: ClientTransport = {
  // 一元调用：转交自研 axios 封装（token 注入/401 刷新/错误拦截全部沿用）
  unary(path, method, body, _meta) {
    return requestApi({ body, method, path });
  },
  // 后端仅提供 REST（无 gRPC server，见 TECH_STACK §4.1），流式方法不可用；
  // 生成接口要求其存在，故以显式报错实现，避免被误调用后静默失败。
  serverStream() {
    throw new Error('REST 传输层不支持 serverStream');
  },
  duplexStream() {
    throw new Error('REST 传输层不支持 duplexStream');
  },
};

// 导出全局唯一的 apiClient 实例
export const apiClient = createApiClient(transport);
