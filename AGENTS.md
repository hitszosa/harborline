# Harborline - AI Agent Guide

## 项目概述

**Harborline**（`github.com/hitszosa/harborline`）是一个基于 Kubernetes Operator 模式的声明式外部网络服务编排与管理系统（API
组：`harborline.osa.moe/v1alpha1`）。

项目旨在打通“集群外动态网络资源变化”到“集群内网络服务配置生效与稳定访问”之间的自动化闭环，通过
CRD 统一建模外部数据源、上游端点、网络服务与流量策略，由多控制器协同完成资源拉取与标准化、节点连通性与端点健康探测、数据平面配置与工作负载编排、策略分流及故障自动恢复，并通过
Kubernetes `Service` 为上层应用提供稳定的访问入口。

**技术栈与环境基线：**

- Go `1.26`、Kubebuilder v4（**单组布局 single-group layout**）
- `sigs.k8s.io/controller-runtime v0.25`、`k8s.io/api v0.37`
- 测试：Ginkgo v2 + Gomega + `envtest`（单元测试/集成测试）、Kind（E2E 测试）
- 代码检查：`golangci-lint v2` + 自定义 `logcheck` 插件（`sigs.k8s.io/logtools`）

---

## 核心领域模型（CRD 设计）

所有核心自定义资源均位于单组 API **`harborline.osa.moe/v1alpha1`**（`api/v1alpha1/`），作用域为 **`Namespaced`**。

| Kind                     | 职责与核心建模要素                                                                                                                                                                                                                                                         |
|:-------------------------|:---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| **`ExternalDataSource`** | **外部数据源**：定义外部资源清单 URL（HTTP/HTTPS）、认证引用（`SecretKeySelector`，支持 `basic`/`bearer`/`query`，已使用 CEL `XValidation` 校验）、同步周期及解析校验规则。`status` 记录同步结果（`Conditions`）、尝试/成功/下次同步时间、有效端点数与内容摘要。           |
| **`UpstreamEndpoint`**   | **上游端点**：由 **DataSource Controller 自动生成和维护**的标准化端点模型。`spec` 包含来源引用、地址、端口、协议及必要的认证 `Secret` 引用，并通过标签支持分类筛选。`status` 记录**数据平面实际出站视角**下的可用性、延迟、检测时间及 `Conditions`。                       |
| **`NetworkService`**     | **网络服务**：声明接入协议、监听参数、期望副本数、节点选择约束（可匹配节点连通性标签）、服务暴露方式、`StreamPolicy` 引用，以及上游端点来源（**单端点引用或标签选择器二选一，需互斥校验**）。`status` 反馈可用副本数、已生效配置版本（目标配置哈希）、就绪状态及异常原因。 |
| **`StreamPolicy`**       | **端点选择策略**：定义候选端点的优选、健康探测与切换规则，包括策略类型（标签、可用性、延迟等）、探测目标、探测周期、超时时间、切换容差（防抖/迟滞）以及切换时已有连接的处理方式。                                                                                          |

---

## 系统架构与三控制器职责边界

Harborline Operator 由三个职责清晰、通过 Kubernetes API 协同工作的控制器组成，**禁止在实现中混淆三者职责**：

```text
集群外动态网络资源 (HTTP 清单等)
        │  定时轮询
        ▼
┌──────────────────────┐        创建/更新/清理
│ DataSource Controller│ ──────────────────────────► UpstreamEndpoint CR
└──────────────────────┘                                     ▲   │
                                           写入健康状态      │   │ 监听变化
┌──────────────────────┐   写入节点连通标签                  │   ▼
│ Endpoint Controller  │ ──► Node Labels           ┌──────────────────────────┐
│ (依据 StreamPolicy)  │                           │ NetworkService Controller│
└──────────▲───────────┘                           └────────────┬─────────────┘
           │ 端点健康反馈（基于数据平面实际出站路径）           │ 创建/更新
           │                                                    ▼
           └────────────── Deployment (数据平面 Pod) ◄── ConfigMap / Secret
                                 │         ▲
                   按 StreamPolicy 转发     │ 稳定 L4 入口 (Service)
                                 ▼         │
                            上游端点    上层应用
```

### 1. DataSource Controller（外部资源发现与同步）

- **协调对象**：`ExternalDataSource`，管理并归属对应的 `UpstreamEndpoint`。
- **协调流程**：
    1. 按同步周期读取 `ExternalDataSource.spec` 及引用的认证 `Secret`，通过 HTTP 等方式拉取外部资源清单。
    2. 对清单进行解析、校验、标准化，并计算内容摘要。
    3. 比对期望端点集合与现有 `UpstreamEndpoint`：
         - **无变化**：仅更新同步结果与时间戳后结束，不触发无效写入。
         - **有变化**：按差异创建、更新或清理 `UpstreamEndpoint` CR（设置合理的 OwnerReference / 标签），由
           `NetworkService Controller` 通过 watch 自动感知。
    4. 更新 `ExternalDataSource.status`（同步结果、最近成功时间、有效端点数、内容摘要等）。
- **容错底线（必须遵守）**：当外部数据源暂时不可用或返回无效/格式错误数据时，**必须保留最近一次有效配置与已生成的有效
  `UpstreamEndpoint`**，严禁清空现有有效端点；在 `status` 中记录失败原因并按策略重试。

### 2. NetworkService Controller（数据平面配置生成与编排）

- **协调对象**：`NetworkService`，通过 `.Owns()` 管理 `ConfigMap`、`Secret`、`Deployment`、`Service`，并通过 `.Watches()` 响应关联
  `UpstreamEndpoint` 与 `StreamPolicy` 变化。
- **协调流程**：
    1. 读取 `NetworkService.spec`、关联的 `StreamPolicy` 及单端点引用/标签选择器。
    2. 解析候选 `UpstreamEndpoint`，生成期望的数据平面配置并计算确定性的**目标配置哈希**。
    3. **幂等与防抖检查**：若目标配置哈希与现有集群资源实际状态一致，则不修改工作负载，避免重复协调造成不必要的资源重建或
       Pod 滚动重启。
    4. 按差异创建或更新：
         - `ConfigMap`：非敏感网络服务配置。
         - `Secret`：敏感认证凭据。
         - `Deployment`：数据平面工作负载（副本数、节点选择约束、配置哈希触发滚动更新）。
         - `Service`：稳定的四层访问入口，解耦上层应用与数据平面 Pod 滚动更新/重建。
    5. 观测工作负载就绪状态与已生效配置版本，更新 `NetworkService.status`。当所有候选端点均不可用时，需反馈明确的不可用状态及原因。

### 3. Endpoint Controller（主动健康探测与节点连通性维护）

- **协调与观测对象**：`UpstreamEndpoint`、`StreamPolicy`、`Node`，并观测 `Pod`、`Service` 与 `ExternalDataSource` 状态。
- **两类探测维度（必须分开检测、分开记录与展示）**：
    1. **上游端点健康探测**：依据 `StreamPolicy`（探测目标、周期、超时）**基于数据平面实际出站路径**检测上游端点的可用性与延迟，并写入
       `UpstreamEndpoint.status`（可用性、延迟、检测时间）。
    2. **集群节点连通性检测**：周期性检测各集群 `Node` 的外部网络连通性，并将结果写入 **`Node` 标签**，供 `NetworkService`
       调度约束和外部自动化运维/告警程序使用。
- **防抖原则**：端点健康状态与节点连通性均无变化时，直接结束本轮探测，避免无效 API 写入；发生健康变化时更新状态以触发下游重新协调。

---

## 数据平面、流量策略与安全规范

- **凭据安全（Secret Hygiene）**：所有敏感凭据（数据源认证 Token/密码、上游端点认证信息等）必须通过 Kubernetes `Secret`（
  `SecretKeySelector` 或 Secret 卷挂载）传递，**严禁明文出现在 CRD `spec`、`ConfigMap`、事件或日志中**。
- **稳定服务入口**：上层业务只通过 `NetworkService` 暴露的 `Service` 接入；配置更新、Pod 重建或上游端点切换后，上层应用应能通过原
  `Service` 地址继续或重新建立连接。
- **流量策略语义**：基于标签与可用性筛选候选端点，结合延迟、切换容差及策略声明确定新建连接所使用的上游；切换时需遵循
  `StreamPolicy` 对已有连接的处理约定。
- **可观测性要求**：通过 `status` 子资源（`metav1.Condition`）、`Node` 标签、结构化日志及 Prometheus
  指标完整呈现数据源同步、网络探测、配置更新与故障恢复过程。

---

## 项目结构

本项目使用 Kubebuilder v4 **单组布局（single-group layout）**，API 组为 `harborline.osa.moe`，版本为 `v1alpha1`：

```text
cmd/main.go                            Manager 入口（注册 Scheme、Controllers、Webhooks、Metrics/Healthz）
api/v1alpha1/
  ├── groupversion_info.go             API 组注册（harborline.osa.moe/v1alpha1）
  ├── externaldatasource_types.go      ExternalDataSource CRD 定义（已初始化）
  ├── <kind>_types.go                  后续通过 kubebuilder 生成的 CRD 定义
  └── zz_generated.deepcopy.go         自动生成（DO NOT EDIT）
internal/
  ├── controller/                      三个控制器的 Reconciler 与 envtest 测试（suite_test.go）
  ├── webhook/                         （如需）Validating/Defaulting Webhooks
  └── <domain packages>/               （规划）外部清单解析器、配置生成器、探测组件、指标等内部包
config/
  ├── crd/bases/                       自动生成的 CRD YAML（DO NOT EDIT）
  ├── rbac/role.yaml                   自动生成的 ClusterRole（DO NOT EDIT）
  ├── samples/                         示例 CR（可编辑维护）
  ├── default/                         Kustomize 默认部署入口（namespace: harborline-system）
  └── manager/                         Controller Manager Deployment（受限 Pod Security Standards）
test/e2e/                              基于 Kind 的端到端测试套件
hack/boilerplate.go.txt                Apache-2.0 版权头模板（HITSZ Open Source Association）
.golangci.yml / .custom-gcl.yml        Linter 与自定义 logcheck 插件配置
Makefile                               构建、生成、检查、测试与部署命令
PROJECT                                Kubebuilder 元数据（DO NOT EDIT）
```

> 除非经过明确架构讨论，否则**保持单组布局**，不要转换为 multi-group layout。

---

## 硬性约束（Critical Rules）

### 1. 严禁手动编辑自动生成文件

- `config/crd/bases/*.yaml` — 由 `make manifests` 生成
- `config/rbac/role.yaml` — 由 `make manifests` 生成
- `config/webhook/manifests.yaml` — 由 `make manifests` 生成
- `**/zz_generated.*.go` — 由 `make generate` 生成
- `PROJECT` — 由 `kubebuilder` CLI 维护

### 2. 严禁删除脚手架标记

不要删除代码或配置中的 `// +kubebuilder:scaffold:*` 和 `# +kubebuilder:scaffold:*` 注释，Kubebuilder CLI 依赖这些标记注入注册代码。

### 3. 保持项目目录结构并使用 CLI 脚手架

- 不要随意移动 Kubebuilder 生成的文件位置。
- 新增 CRD、Controller 或 Webhook 时，**必须使用 `kubebuilder create api` / `kubebuilder create webhook`**，不要手工拼凑脚手架文件。

### 4. 版权头规范

新建 Go 源文件需使用 `hack/boilerplate.go.txt` 中的 Apache-2.0 版权头（`Copyright 2026 HITSZ Open Source Association`）。

### 5. E2E 测试必须使用隔离的 Kind 集群

E2E 测试默认针对独立 Kind 集群（`KIND_CLUSTER=harborline-test-e2e`）运行，**严禁直接对开发/生产集群执行 E2E 测试**。

---

## 变更后的必做检查

**修改 `api/v1alpha1/*_types.go` 或任何 `+kubebuilder:*` 标记（含 RBAC 标记）后：**

```bash
make manifests   # 重新生成 CRD / RBAC / Webhook manifests
make generate    # 重新生成 DeepCopy 方法
```

**修改任何 `*.go` 文件后：**

```bash
make lint-fix    # 运行 golangci-lint（含自定义 logcheck）并自动修复格式/风格问题
make test        # 运行基于 envtest 的单元测试与控制器集成测试
```

---

## Harborline 脚手架命令速查

### 为已存在的 CRD 补建控制器（如 ExternalDataSource）

```bash
kubebuilder create api --group harborline --version v1alpha1 --kind ExternalDataSource \
  --resource=false --controller=true
```

### 创建新的 CRD（与控制器）

```bash
# 例如 UpstreamEndpoint、NetworkService、StreamPolicy
# 注意：按三控制器划分，并非每个 CRD 都需要独立 Reconciler，请按需指定 --controller=true/false
kubebuilder create api --group harborline --version v1alpha1 --kind UpstreamEndpoint --resource=true --controller=true
kubebuilder create api --group harborline --version v1alpha1 --kind NetworkService --resource=true --controller=true
kubebuilder create api --group harborline --version v1alpha1 --kind StreamPolicy --resource=true --controller=false
```

### 创建监听核心 K8s 资源的控制器（如需独立监听 Node）

```bash
kubebuilder create api --group core --version v1 --kind Node \
  --resource=false --controller=true
```

### 创建 Webhooks（当 CEL 校验不足以满足需求时）

```bash
kubebuilder create webhook --group harborline --version v1alpha1 --kind NetworkService \
  --defaulting --programmatic-validation
```

- 优先使用 CRD OpenAPI schema 与 CEL `XValidation` 完成静态校验，降低运维复杂度；仅在需要跨字段复杂逻辑或默认值动态计算时引入
  Webhook。
- 若使用 `--force` 重新脚手架，务必先备份自定义逻辑并在生成后恢复。

---

## 编码、API、控制器与日志规范

### Go 与 Linter 约束（`.golangci.yml`）

- **禁止导入 `sort` 包**（`depguard` 规则 `forbid-sort-pkg`）：统一使用 Go 标准库 `slices` 包替代。
- **启用 `logcheck` 插件**（`.custom-gcl.yml`）：自动检查结构化日志调用与键值对平衡性。
- 同时启用 `ginkgolinter`、`revive`（`comment-spacings`、`import-shadowing`）、`modernize`（禁用 `omitzero`）、`errcheck`、
  `prealloc`、`goconst`、`gocyclo`、`govet`、`staticcheck`、`misspell`、`unconvert`、`unparam`、`unused`、`gofmt`、`goimports`。

### API 设计规范（`api/v1alpha1/*_types.go`）

```go
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
```

- **状态条件**：统一使用 `[]metav1.Condition`（配合 `+listType=map`、`+listMapKey=type`），不要自定义零散字符串状态字段。
- **时间与周期**：时间使用 `*metav1.Time`（非裸字符串）；持续时间优先遵循统一格式并做严格校验。
- **声明式校验**：优先使用 `+kubebuilder:validation:*` 与 CEL `XValidation`（如认证方式与配置子结构绑定、`NetworkService`
  的单端点引用与标签选择器互斥）。
- **K8s API 约定**：遵循 `spec` / `status` / `metadata` 标准结构、camelCase JSON 字段名，以及完整的 GoDoc 注释（用于生成 CRD
  schema 描述）。

### 控制器设计规范（`internal/controller/*_controller.go`）

- **按最小权限声明 RBAC 标记**（示例）：

```go
// +kubebuilder:rbac:groups=harborline.osa.moe,resources=externaldatasources;upstreamendpoints;networkservices;streampolicies,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=harborline.osa.moe,resources=externaldatasources/status;upstreamendpoints/status;networkservices/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=harborline.osa.moe,resources=externaldatasources/finalizers;networkservices/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=configmaps;secrets;services,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=nodes,verbs=get;list;watch;patch;update
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch
```

（每个控制器仅声明自身实际所需的资源和动词。）

- **幂等协调**：同一资源多次执行 `Reconcile` 结果一致，稳态下不产生多余更新或资源重建。
- **避免更新冲突**：更新前重新 `r.Get` 或使用 `r.Patch` / `r.Status().Patch`（或 `controllerutil.CreateOrUpdate`）。
- **归属与垃圾回收**：对控制器创建的 `UpstreamEndpoint`、`ConfigMap`、`Secret`、`Deployment`、`Service` 设置
  `SetControllerReference`。
- **事件驱动为主**：通过 `.Owns()` 和 `.Watches()` 监听关联资源变化；`RequeueAfter` 仅用于周期性数据源拉取、周期性健康探测及失败重试。
- **优雅清理**：若涉及外部资源或跨命名空间副作用，使用 Finalizer 保障清理完成。

### 日志规范（Kubernetes Logging Style，`logcheck` 强制校验）

- 消息首字母大写，**末尾不加句号**。
- 使用主动语态、过去时，明确对象类型（如 `"Deleted Deployment"` 而非 `"Deleted"`）。
- 键值对必须成对平衡，使用 `log := logf.FromContext(ctx)`（或 `log.FromContext(ctx)`）。

```go
log.Info("Starting reconciliation", "networkService", req.NamespacedName)
log.Info("Created Deployment", "name", deploy.Name, "namespace", deploy.Namespace)
log.Error(err, "Failed to sync ExternalDataSource", "name", ds.Name)
```

参考：https://github.com/kubernetes/community/blob/master/contributors/devel/sig-instrumentation/logging.md#message-style-guidelines

---

## 测试与验收要求

### 运行测试

```bash
make test              # 单元测试与 envtest 控制器测试（自动拉起本地 kube-apiserver + etcd）
make test-e2e          # 在独立 Kind 集群（harborline-test-e2e）运行 E2E 测试并自动清理
make run               # 使用当前 kubeconfig 在本地运行 manager
```

测试基于 **Ginkgo + Gomega**（BDD 风格），参见 `internal/controller/suite_test.go` 与 `test/e2e/e2e_suite_test.go`。

### 核心验证场景矩阵（对应立项验收标准）

编写控制器单元测试、集成测试及 E2E 测试时，需重点覆盖以下六类场景：

1. **资源同步与配置幂等**：外部清单中端点的新增、修改、移除能够正确同步至 `UpstreamEndpoint`
   及数据平面配置并被运行实例加载；期望状态与实际状态一致时，重复协调不触发不必要的资源重建或 Pod 重启。
2. **端点选择与流量策略**：至少准备 2 个候选上游端点，分别验证标签筛选、可用性判断与延迟优选规则；当全部候选端点均不可用时，验证
   `status` 明确反映不可用状态与原因。
3. **节点连通性与调度约束**：构造节点外部连通状态不同或发生变化的场景，验证 `Node` 标签与实际一致，新建数据平面 Pod
   遵循声明的节点选择约束；验证上游端点健康检测走数据平面实际出站路径，且与节点连通性分开记录与展示。
4. **故障恢复与异常容错**：
    - 删除数据平面 Pod -> 副本自动恢复；
    - 当前上游端点失效 -> 存在可用候选端点时自动切换；
    - 外部数据源不可用或返回无效数据 -> **保留最近有效配置**、在 `status` 反馈失败原因并按设定重试；
    - 故障恢复后，上层应用能继续通过原 `Service` 地址重新建立可用连接。
5. **状态反馈与可观测性**：验证 `ExternalDataSource`/`UpstreamEndpoint`/`NetworkService` 的 `status`、`Node` 标签、结构化日志及
   Prometheus 基础指标与实际运行状态一致。
6. **可复现交付**：维护可用的 `config/samples/` 配置示例，并在测试记录中关注配置生效、故障检测与故障恢复耗时。

---

## 部署与发布流程

### 开发部署

```bash
# 1. 重新生成 manifests 与代码
make manifests generate

# 2. 构建并推送（或导入 Kind）镜像
export IMG=<registry>/harborline:<tag>
make docker-build docker-push IMG=$IMG
# 本地 Kind 调试：kind load docker-image $IMG --name <cluster>

# 3. 安装 CRD 并部署 Manager（默认命名空间：harborline-system）
make deploy IMG=$IMG

# 4. 应用示例资源并查看日志
kubectl apply -k config/samples/
kubectl logs -n harborline-system deployment/harborline-controller-manager -c manager -f
```

### 发布方式

- **YAML Bundle（Kustomize）**：运行 `make build-installer IMG=<registry>/harborline:<tag>` 生成 `dist/install.yaml`
  ，便于用户通过单条 `kubectl apply -f` 安装。
- **Helm Chart（可选）**：通过 `kubebuilder edit --plugins=helm/v2-alpha` 生成 Helm Chart；后续若新增 Webhook 或修改清单需
  `--force` 重新生成时，注意先备份自定义 `values.yaml` 与 `manager.yaml`。

---

## 参考资料

- **Kubebuilder Book**: https://book.kubebuilder.io
- **Good Practices**: https://book.kubebuilder.io/reference/good-practices.html
- **Markers Reference**: https://book.kubebuilder.io/reference/markers.html
- **controller-runtime FAQ**: https://github.com/kubernetes-sigs/controller-runtime/blob/main/FAQ.md
- **Kubernetes API
  Conventions**: https://github.com/kubernetes/community/blob/master/contributors/devel/sig-architecture/api-conventions.md
- **Kubernetes Logging
  Conventions**: https://github.com/kubernetes/community/blob/master/contributors/devel/sig-instrumentation/logging.md#message-style-guidelines
- **Operator Pattern**: https://kubernetes.io/docs/concepts/extend-kubernetes/operator/
