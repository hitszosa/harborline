# Harborline

**Harborline** 是一个基于 Kubernetes Operator 模式的声明式外部网络服务编排与管理系统。

Harborline 旨在打通“集群外动态网络资源变化”到“集群内网络服务配置生效与稳定访问”之间的自动化闭环，通过自定义资源（CRD）与多控制器协同，为集群内上层应用提供稳定、可观测、可自愈的外部网络服务入口。

> [!WARNING]
> Harborline 目前处于积极开发阶段（`v1alpha1`），API 与实现仍在持续演进，目前不建议在生产环境使用。

## 核心特性

- **声明式领域建模**：通过 `ExternalDataSource`、`UpstreamEndpoint`、`NetworkService`、`StreamPolicy` 四类 CRD，将外部资源发现、端点标准化、服务编排与流量策略清晰解耦。
- **外部资源自动同步与容错保底**：周期性拉取、解析、校验并标准化外部资源清单，基于内容摘要增量更新端点；数据源不可用或返回无效数据时保留最近有效配置，避免服务中断。
- **幂等配置编排与稳定入口**：依据候选端点与策略自动生成数据平面配置，通过确定性配置哈希避免无变更时的重复重建；以 Kubernetes `Service` 提供稳定四层入口，屏蔽底层 Pod 滚动更新与上游切换。
- **分离式主动网络探测**：定期检测集群各节点的外部网络连通性并写入 `Node` 标签，供调度约束与外部运维程序使用；同时基于数据平面实际出站路径探测上游端点健康与延迟，与节点连通性分开记录和展示。
- **策略驱动分流与自动恢复**：支持基于标签、可用性、延迟、切换容差及已有连接处理规则进行端点优选与故障自动切换；数据平面 Pod 异常时自动恢复副本。
- **凭据安全与全链路可观测**：敏感认证信息统一通过 Kubernetes `Secret` 管理，避免明文暴露；通过 `status`（`metav1.Condition`）、`Node` 标签、结构化日志与 Prometheus 指标呈现系统运行状态。

## 核心资源模型

所有自定义资源均位于 `harborline.osa.moe/v1alpha1` API 组，作用域为 `Namespaced`：

| Kind | 职责与核心能力 |
| :--- | :--- |
| **`ExternalDataSource`** | **外部数据源**：声明外部资源清单 URL（HTTP/HTTPS）、认证 `Secret` 引用（支持 `basic`/`bearer`/`query`）、同步周期与解析校验规则；`status` 记录同步条件、同步时间、有效端点数与内容摘要。 |
| **`UpstreamEndpoint`** | **上游端点**：由 `DataSource Controller` 自动生成和维护的标准化端点模型，包含来源、地址、端口、协议、认证 `Secret` 引用及分类标签；`status` 记录数据平面实际出站视角下的可用性、延迟与检测时间。 |
| **`NetworkService`** | **网络服务**：声明接入协议、监听参数、期望副本数、节点选择约束、服务暴露方式、`StreamPolicy` 引用，以及上游来源（单端点引用或标签选择器二选一）；`status` 反馈可用副本数、已生效配置版本与就绪状态。 |
| **`StreamPolicy`** | **端点选择策略**：定义候选端点的筛选、优选、探测与切换规则，包括策略类型、探测目标、探测周期、超时时间、切换容差及切换时已有连接的处理方式。 |

## 开发路线

- [x] 项目脚手架搭建（Kubebuilder v4 单组布局、Lint 与测试流水线）
- [x] `ExternalDataSource` CRD 初步定义与认证参数 CEL 校验
- [ ] `UpstreamEndpoint`、`NetworkService`、`StreamPolicy` CRD 定义与校验
- [ ] `DataSource Controller` 实现（清单拉取、解析标准化、摘要比对与异常容错）
- [ ] `NetworkService Controller` 实现（配置生成、哈希幂等协调与数据平面生命周期管理）
- [ ] `Endpoint Controller` 实现（节点连通性标签与基于数据平面出站路径的端点健康探测）
- [ ] 流量策略（标签、可用性、延迟优选与切换容差）、可观测性指标及端到端测试验证

## 本地开发

### 环境要求

- Go `1.26+`
- Kubebuilder v4（新增 CRD / Controller / Webhook 时使用）
- Docker 与 [Kind](https://kind.sigs.k8s.io/)（运行端到端测试时需要）

### 常用开发命令

```bash
# 重新生成 CRD、RBAC 清单与 DeepCopy 代码
make manifests generate

# 运行代码静态检查（golangci-lint v2 + 自定义 logcheck 插件）
make lint
make lint-fix

# 运行基于 envtest 的单元测试与控制器集成测试
make test

# 在独立 Kind 集群中运行 E2E 测试并自动清理
make test-e2e

# 查看所有可用 Makefile 目标
make help
```

## 开源协议

Copyright 2026 HITSZ Open Source Association

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

完整协议文本见 [LICENSE](LICENSE)。
