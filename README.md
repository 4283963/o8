# Clip-Sync

跨设备剪贴板同步工具 - 在局域网内多台电脑之间实时同步剪贴板内容，无需云端服务器。

## 功能特性

- 🔄 **实时同步**：剪贴板内容自动同步到局域网内所有设备
- 🔒 **端到端加密**：使用 AES-256-GCM 加密传输数据
- 📋 **历史记录**：保存最近 100 条剪贴板内容
- 🏷️ **分类管理**：支持工作、个人、代码等分类
- 🖥️ **设备发现**：自动发现局域网内的其他设备
- 🎨 **轻量界面**：悬浮窗设计，不占用任务栏空间

## 架构设计

```
┌─────────────────┐         ┌─────────────────┐
│   Electron UI   │         │   Electron UI   │
│  (悬浮窗界面)    │         │  (悬浮窗界面)    │
└────────┬────────┘         └────────┬────────┘
         │ HTTP/WebSocket            │ HTTP/WebSocket
         ▼                           ▼
┌─────────────────┐         ┌─────────────────┐
│   Go Service    │◄───────►│   Go Service    │
│  (本地服务)      │ TCP/加密 │  (本地服务)      │
└────────┬────────┘         └────────┬────────┘
         │                           │
         ▼                           ▼
    系统剪贴板                    系统剪贴板
```

## 项目结构

```
o8/
├── backend/                 # Go 后端服务
│   ├── main.go             # 入口文件
│   ├── clipboard/          # 剪贴板监听模块
│   ├── network/            # 网络同步模块
│   │   ├── discovery.go    # UDP 设备发现
│   │   └── sync.go         # TCP 数据同步
│   ├── crypto/             # 加密模块
│   ├── api/                # HTTP API 服务
│   ├── go.mod
│   └── go.sum
├── frontend/               # Electron 前端
│   ├── main.js            # Electron 主进程
│   ├── preload.js         # 预加载脚本
│   ├── package.json
│   └── renderer/          # 渲染进程
│       ├── index.html
│       ├── style.css
│       └── app.js
└── README.md
```

## 快速开始

### 1. 启动后端服务

```bash
cd backend
go mod tidy
go run main.go
```

后端服务将启动以下端口：
- **9527** - TCP 同步端口（接收其他设备的剪贴板数据）
- **9528** - HTTP API 端口（前端通信）
- **9529** - UDP 广播端口（设备发现）

### 2. 启动前端界面

```bash
cd frontend
npm install
npm start
```

### 3. 在多台设备上运行

在局域网内的多台电脑上同时运行后端和前端，它们会自动发现彼此并同步剪贴板内容。

## 配置说明

在 `backend/main.go` 中可以修改以下配置：

```go
const (
    defaultSyncPort      = 9527  // TCP 同步端口
    defaultAPIPort       = 9528  // HTTP API 端口
    defaultBroadcastPort = 9529  // UDP 广播端口
    defaultPassword      = "clip-sync-default-key" // 加密密钥
    defaultMaxHistory    = 100   // 最大历史记录数
)
```

**重要**：所有设备必须使用相同的加密密钥才能正常同步。

## API 接口

### 获取剪贴板历史
```
GET /api/history
```

### 获取设备列表
```
GET /api/peers
```

### 更新分类
```
POST /api/category
Content-Type: application/json

{
    "id": "20250101120000-abcdef",
    "category": "work"
}
```

### 删除记录
```
POST /api/delete
Content-Type: application/json

{
    "id": "20250101120000-abcdef"
}
```

### 清空历史
```
POST /api/clear
```

### WebSocket 实时更新
```
WS /ws
```

消息格式：
```json
{
    "type": "new_clipboard",
    "content": {
        "id": "...",
        "type": "text",
        "text": "...",
        "category": "uncategorized",
        "timestamp": "...",
        "source": "local"
    }
}
```

## 使用说明

1. **查看历史**：启动后悬浮窗会显示最近的剪贴板内容
2. **复制内容**：点击任一历史记录即可复制到剪贴板
3. **分类管理**：悬停在记录上，点击"分类"按钮选择分类
4. **删除记录**：点击"删除"按钮移除单条记录
5. **设备列表**：切换到"设备列表"标签查看在线设备
6. **隐藏窗口**：点击右上角的"—"按钮或系统托盘图标

## 系统要求

- Go 1.21+
- Node.js 16+
- 支持的操作系统：macOS, Windows, Linux

## 安全说明

- 所有传输数据均使用 AES-256-GCM 加密
- 加密密钥在多台设备间需要保持一致
- 建议修改默认加密密钥
- 仅在局域网内同步，不经过云端

## 许可证

MIT License
