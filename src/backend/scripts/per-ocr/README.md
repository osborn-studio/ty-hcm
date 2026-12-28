# 员工证卡离线识别进程

用户已选择 PaddleOCR。本适配只在 Linux 本机受控目录中收发一个字段号、一张原图和单项读数。业务仍由 Go 服务核权、密封、比对并记录提示。缺件、认证失败、人工项、未启用、超时、繁忙、进程退出和依赖异常均不能自动作出人事决定。用户授权的实际照片复测仍待进行。

## 依赖和许可

试验平台为 Linux ARM64、Python 3.12.13。基础镜像固定为 `python@sha256:57cd7c3a7a273101a6485ba99423ee568157882804b1124b4dd04266317710de`（Python 采用 PSF 许可，基础系统各包保留原许可）。内核须支持 pidfd。下表的版本和逐文件 SHA-256 以本目录 [SHA256SUMS](SHA256SUMS) 对应，其他架构须另外核定制品和校验值。

| 组件 | 版本 | 许可 |
| --- | --- | --- |
| [PaddleOCR 检测模型及配置](https://huggingface.co/PaddlePaddle/PP-OCRv5_mobile_det_onnx/tree/e6f4fa85f00e168c862bc462aebca69eef9b3d3d) | PP-OCRv5 mobile ONNX，e6f4fa85f00e168c862bc462aebca69eef9b3d3d | Apache-2.0 |
| [PaddleOCR 识别模型及字典](https://huggingface.co/PaddlePaddle/PP-OCRv5_mobile_rec_onnx/tree/ed152b8b495f84de93cda5709d768548a9127622) | PP-OCRv5 mobile ONNX，ed152b8b495f84de93cda5709d768548a9127622 | Apache-2.0 |
| [onnxruntime](https://pypi.org/project/onnxruntime/1.23.2/) | 1.23.2 CPU | MIT |
| [opencv-python-headless](https://pypi.org/project/opencv-python-headless/4.12.0.88/) | 4.12.0.88 | OpenCV 采用 Apache-2.0，打包工具和内嵌组件见包内 LICENSE 和 LICENSE-3RD-PARTY |
| numpy、protobuf | 2.2.6、7.37.1 | BSD-3-Clause 及随包原声明 |
| coloredlogs、humanfriendly、PyYAML | 15.0.1、10.1、6.0.3 | MIT |
| flatbuffers、packaging | 26.12.11、26.4 | Apache-2.0，packaging 另可选 BSD-2-Clause |
| sympy、mpmath | 1.14.0、1.3.0 | BSD，各自保留原声明 |

保留 PaddlePaddle/PaddleOCR 项目的 [Apache 2.0 声明](https://github.com/PaddlePaddle/PaddleOCR/blob/main/LICENSE) 和本目录[许可全文](LICENSE-APACHE-2.0)。使用原始模型、配置和字典，输入输出处理由本项目实现。分发时保留制品随附的版权、许可、第三方说明及适用的 NOTICE 文件。替换模型、字典、处理算法或运行包后同步升服务端引擎版本并复核。

## 在隔离部署目录准备

1. 在获准的备料环境，从上表两个官方固定版本分别取 `inference.onnx` 和 `inference.yml`，按检测和识别改名为 `models/det.onnx`、`models/det.yml`、`models/rec.onnx`、`models/rec.yml`。从 [PyPI](https://pypi.org/) 各项目官方版本的文件页取清单列出的原名 wheel 到 `wheels`。备好固定摘要基础镜像。数据目录不在工作树内，运行时禁网，不下载、不更新。
2. 在服务器只读目录 `APP` 放 `worker.py`、`model_files.py`、`recognize.py`、许可和清单。下列命令从外部制品目录 `PKG` 验证、安装到全新的 `LIB`，这些环境变量使用绝对路径。只在安装阶段写入空的运行库目录。禁止将模型、运行包、照片或读数加入 Git。
3. 用后端服务的专用非 root 身份在本机临时文件系统创建空目录 `IPC`，权限 0700。仅挂载这个专用目录，其他目录只读。启动主服务时把 `PLAT_PER_OCR_DIR` 设为该绝对路径，可另用 `PLAT_PER_OCR_SLOTS` 把同时识别上限设为 1～8（缺省 1）。目录未配置、权限或套接字不可用，或模型核对失败致使进程未绑定 `reader.sock` 时，服务端按停用处理，人工核验照常，启动不失败。目录使用者、模型来源和只读挂载都需核实，不复用未知的残留套接字。

~~~sh
set -eu
BASE=python@sha256:57cd7c3a7a273101a6485ba99423ee568157882804b1124b4dd04266317710de
(cd "$PKG" && sha256sum -c "$APP/SHA256SUMS")
docker run --rm --pull=never --network=none --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges --cpus=2 --memory=2g --memory-swap=2g \
  --tmpfs /tmp:size=640m,noexec,nosuid,nodev -v "$APP:/app:ro" \
  -v "$PKG/wheels:/wheels:ro" -v "$PKG/models:/models:ro" -v "$LIB:/libs" \
  "$BASE" sh -ec 'cd / && sha256sum -c /app/SHA256SUMS &&
    python -m pip install --no-index --no-deps --no-compile --no-cache-dir --target /libs \
      $(cut -d" " -f3 /app/SHA256SUMS | grep "^wheels/")'
docker run --rm --pull=never --network=none --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges --cpus=2 --memory=2g --memory-swap=2g \
  --pids-limit=48 --ulimit core=0 --log-driver=none --user "$(id -u):$(id -g)" \
  -v "$APP:/app:ro" -v "$PKG/models:/models:ro" -v "$LIB:/libs:ro" \
  -v "$IPC:/run/per-ocr" -e PYTHONPATH=/libs -e HOME=/nonexistent \
  -w /app "$BASE" python -B worker.py
~~~

## 运行边界与复验

- 父进程在绑定 `reader.sock` 前仅用标准库，逐个核对 `det.onnx`、`rec.onnx`、`det.yml`、含字典的 `rec.yml`。缺文件、摘要不符或清单漏列、重复时退出码为 1，不创建套接字。部署方应监控进程退出状态，按离线清单核实制品后再启动。启动不加载 OpenCV 和推理库，不能替代实际识别试验。子进程每次加载文件仍核对本次读取的字节。
- 不挂网络、代理、数据库、宿主机管理套接字或照片目录。启动和子进程均检查已启用网卡。只在私有目录监听 `reader.sock`。每个进程组同时最多一张图，子进程 7 秒硬截止，6 秒 CPU 上限，地址空间和容器内存各 2 GiB。Go 端最长 8 秒。PNG 或 JPEG 限 20 MiB、单边 8192 像素、总计 1200 万像素。超出识别限制走人工，原件提交遵守原规则。
- 帧头为一字节字段码和四字节大端图片长度。N、I、T、D、B、C、H 分别为姓名、证号、证件种类、有效期、银行、卡号、持卡人。返回问号表示看不清，等号后跟唯一的字段值，最长 120 字符。无有效响应按不可用处理。字段不清时不得自行补字。T 的明确居民身份证读数在 Go 端转换成登记码 `ID`。v3 的 H 在图像质量合格时另有两个保留值。只有卡面明确声明本卡未印姓名且无冲突才返回 `=UNPRINTED`，没有可靠姓名候选或读数矛盾则返回 `=CHECK_PRINT`，交 HR 核实是否印名。质量不合格仍返回问号。父进程不读原件，单次子进程以已核 SHA-256 的字节推理，清空输入后退出。禁止在代理、日志、错误或临时文件里保存材料。
- 图像质量检查独立于文字识别。短边不足 280 像素、灰度拉普拉斯方差小于 12、灰度至少 252 的区域超过 3% 或四角亮度中位数极差超过 65 时提醒人工核实。这些是保守提示规则，会误报，也可能漏检。卡号须为 12～19 位非全零十进制数字并通过 Luhn 校验才进入逐字比对。没有可核准的姓名时交 HR 对照实物和本人说明，不能据此断定卡上没印姓名。
- 复测使用专用空目录和包含测试脚本的代码副本，只挂已校验的合成样本到只读 `/samples`。测试容器沿用上文隔离参数。完整制品下运行 `python -B test_fields.py -v` 和 `python -B test_worker.py -v`。用 `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -mod=readonly -c -tags=perocrsample -o "$OUT/sample.test" ./app/admin/service/internal/perocr` 从后端根生成容器测试程序，在同样隔离的运行进程旁执行 `/sample.test -test.v -test.run '^TestPER0022PaddleSamples$'`。不在真实部署挂样本或测试程序。
- 仅故障试验将模型挂载改为 `-v "$PKG/models:/reference:ro" --tmpfs "/models:rw,noexec,nosuid,nodev,mode=0700,uid=$(id -u),gid=$(id -g),size=48m"`。运行 `python -B -S -E test_startup.py -v` 验证故障发生在绑定之前。另运行 `EXPECT_UNAVAILABLE=1 python -B test_worker.py Offline.test_sample -v`，在进程启动后依次移除或改动四件副本，确认没有读数，恢复后再识别合成图。
