import type { Dictionary } from './en';

/** Simplified Chinese copy. Plain, user-facing language; details live in the user guide. */
export const zhCn: Dictionary = {
  lang: 'zh-Hans',
  meta: {
    title: 'FlowLens — HTTP、WebSocket 与 gRPC 抓包工具',
    description:
      'FlowLens 是一款免费开源的桌面抓包工具，支持 Windows、macOS 和 Linux。可捕获 HTTP、HTTPS、WebSocket 和 gRPC 流量，查看消息并调试 API。',
  },
  nav: {
    skip: '跳到正文',
    label: '主导航',
    home: 'FlowLens 首页',
    features: '功能',
    howItWorks: '使用方法',
    download: '下载',
    github: 'GitHub',
    otherLanguage: 'English',
    otherLanguageLabel: 'English version',
  },
  hero: {
    title: '看清应用的网络流量。',
    lead: '用 FlowLens 捕获 HTTP、HTTPS、WebSocket 和 gRPC 流量，查找发起请求的应用，查看服务器返回的内容。抓包记录保存在本机。',
    download: '下载',
    downloadFor: {
      windows: '下载 Windows 版',
      macos: '下载 macOS 版',
      linux: '下载 Linux 版',
    },
    caption: '免费开源，支持 Windows、macOS 与 Linux',
    allDownloads: '其他平台与版本',
    viewOnGitHub: '在 GitHub 上查看',
  },
  screenshot: {
    label: '截图主题',
    light: '浅色',
    dark: '深色',
    altLight: 'FlowLens 浅色主题界面，显示已捕获的请求列表和其中一个请求的详情',
    altDark: 'FlowLens 深色主题界面，显示已捕获的请求列表和其中一个请求的详情',
  },
  features: {
    title: '抓包与接口调试',
    lead: '在同一个桌面应用中定位请求、查看响应并验证修改。',
    items: {
      capture: {
        title: '按应用定位请求',
        body: '通过名称和图标识别发起连接的本机应用，按应用、主机或路径筛选流量。随时暂停录制，不影响现有连接。',
      },
      inspect: {
        title: '查看请求与响应',
        body: '查看请求头、响应头、Cookie、耗时和大小，跟踪实时事件流。还可以检查表单字段，以文本、图片或十六进制预览上传的文件。',
      },
      grpc: {
        title: '查看与调试 gRPC 调用',
        body: 'HTTP 返回 200 时，也能通过 gRPC 状态码判断调用是否成功。导入 .proto 文件或通过服务反射获取定义，解码消息并发起一元或流式调用。',
      },
      replay: {
        title: '编辑与重放',
        body: '在 HTTP 请求编辑器中修改并发送请求，也可使用 Python 脚本。用内置 WebSocket 客户端直接收发消息。',
      },
      rewrite: {
        title: '实时修改流量',
        body: '用重写规则自动修改 URL、请求头、查询参数或文本。用断点暂停 HTTP 请求或响应，编辑后放行或中止。原生 gRPC 调用会跳过断点。',
      },
      organize: {
        title: '保存与分享',
        body: '将 HTTP、WebSocket 和 gRPC 请求草稿保存到集合。重新打开历史会话，导入 HAR 文件，或将流量导出为 HAR 或 CSV。',
      },
    },
  },
  howItWorks: {
    title: '三步开始使用',
    steps: [
      {
        title: '开始捕获',
        body: '点击“启动代理”，然后将浏览器或应用的代理设置为 {address}。在 Windows 和 macOS 上，FlowLens 也可以帮你设置系统代理。',
      },
      {
        title: '开启 HTTPS 解密',
        body: '如需查看加密流量，打开 设置 › 代理 并信任 FlowLens 证书。在 Windows 和 macOS 上，点击一个按钮即可安装。',
      },
      {
        title: '查看与重放',
        body: '双击一条记录查看请求和响应。要修改后再发送，请右键点击 HTTP 请求，选择“编辑”。',
      },
    ],
    guide: '需要帮助？阅读用户指南（英文）',
  },
  download: {
    title: '下载 FlowLens',
    release: '版本 {version}，发布于 {date}',
    releaseUnknown: '最新版本',
    releaseNotes: '更新内容',
    allReleases: '全部版本',
    detected: '当前系统',
    platforms: {
      windows: { name: 'Windows', detail: '安装程序' },
      macos: { name: 'macOS', detail: 'macOS {minimum} 及以上' },
      linux: { name: 'Linux', detail: '需要 GTK 4.14 或更高版本' },
    },
    assets: {
      'windows-x64': '大多数电脑（x64）',
      'windows-arm64': 'ARM 电脑（ARM64）',
      'macos-arm64': 'Apple 芯片（M1 及以上）',
      'macos-universal': '所有 Mac（Intel 或 Apple 芯片）',
      'linux-x64-deb': 'Debian、Ubuntu',
      'linux-x64-rpm': 'Fedora、RHEL',
      'linux-x64-tar': '其他发行版',
      'linux-arm64-deb': 'Debian、Ubuntu',
      'linux-arm64-rpm': 'Fedora、RHEL',
      'linux-arm64-tar': '其他发行版',
      'install-sh': 'install.sh',
      checksums: 'SHA256SUMS',
    },
    captions: {
      'windows-x64': '适用于大多数电脑的安装程序（x64）',
      'windows-arm64': '适用于 ARM 电脑的安装程序',
      'macos-arm64': '适用于搭载 Apple 芯片的 Mac',
      'macos-universal': '适用于所有 Mac（Intel 或 Apple 芯片）',
      'linux-x64': '请选择适合你发行版的安装包（x64）',
      'linux-arm64': '请选择适合你发行版的安装包（ARM64）',
      'linux-unknown': '请选择适合你发行版的安装包',
    },
    linuxArch: { x64: 'x64（Intel 或 AMD）', arm64: 'ARM64' },
    installScript: '使用 .tar.gz 时，请将 {script} 下载到同一文件夹，然后运行 {command}。',
    notes: {
      title: '安装须知',
      warning: 'Windows 安装程序未进行代码签名，Mac 应用也未经 Apple 公证，因此首次打开 FlowLens 时，系统可能会要求你确认。',
      updates: '点击状态栏的更新按钮检查新版本。如果提示打开发布页，请手动下载安装。从 1.0.x 升级需要手动安装一次新版，原有数据会保留。',
      linux: 'Linux 版 FlowLens 2.0.4 使用 GTK 3，从 2.1.0 起需要 GTK 4.14 或更高版本。两者均无需 WebKitGTK。旧版应用内更新可能跳过检查，升级前请确认 GTK 版本。版本过低或无法确认时，请保留当前版本。',
      checksums: { before: '想校验下载的文件？请对照 ', link: 'SHA-256 校验值', after: '。' },
    },
  },
  privacy: {
    title: '捕获的数据只保存在你的电脑上',
    lead: 'FlowLens 会把捕获记录、历史、集合和设置保存在你的电脑上。请负责任地使用。',
    points: [
      '仅检查你拥有或已获授权的设备与网络上的流量。',
      '分享前请检查文件中的敏感信息。开启 HAR 导出脱敏后，常见凭据会被隐藏，但 Protobuf 消息仍会原样保留。其他格式的导出文件不会脱敏。',
      '不再需要查看 HTTPS 流量时，请从系统中移除 FlowLens 证书。',
    ],
    more: '阅读安全说明（英文）',
  },
  footer: {
    license: '{license} 许可证',
    guide: '用户指南',
    releases: '更新日志',
    issues: '反馈问题',
    security: '安全',
    github: 'GitHub',
  },
};
