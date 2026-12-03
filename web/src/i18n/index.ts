export type Locale = 'zh-CN' | 'en'

export interface CopyBundle {
  appTitle: string
  tagline: string
  statusOnline: string
  statusConnecting: string
  statusOffline: string
  rescan: string
  radarTitle: string
  radarSubtitle: string
  radarEmptyTitle: string
  radarEmptyHint: string
  selfLabel: string
  lockedBadge: string
  lookToLock: string
  unlock: string
  sigilCaption: string
  deckTitle: string
  tabCapsule: string
  tabFile: string
  tabScan: string
  packWorkspace: string
  packing: string
  summaryLabel: string
  summaryPlaceholder: string
  promptLabel: string
  promptPlaceholder: string
  targetAgentLabel: string
  beamCapsule: string
  pickFileHint: string
  beamFile: string
  clipboardLabel: string
  clipboardPlaceholder: string
  beamClipboard: string
  requireConsent: string
  scanTitle: string
  scanPickImage: string
  scanHintPlaceholder: string
  scanning: string
  beamDossier: string
  recentReceipts: string
  noReceipts: string
  consentBadge: string
  consentTitleCapsule: string
  consentTitleFile: string
  consentFrom: string
  consentSigil: string
  consentSave: string
  consentDispatch: string
  consentReject: string
  lockFirst: string
  dropOntoPeerHint: string
  clipboardSentLabel: string
  errLockFailed: string
  errPackFailed: string
  errBeamCapsuleFailed: string
  errBeamFileFailed: string
  errBeamClipboardFailed: string
  errScanFailed: string
  errBeamDossierFailed: string
}

export const COPY: Record<Locale, CopyBundle> = {
  'zh-CN': {
    appTitle: 'GAZEDROP XR · 智子快传',
    tagline: '不戴 PICO Space Pro 的是面壁者，戴上 Space Pro 的是三体人',
    statusOnline: '已连 gazedropd :9499',
    statusConnecting: '探测 :9499 中…',
    statusOffline: '未检测到本地 gazedropd',
    rescan: '刷新节点',
    radarTitle: 'KIROSHI 局域网光学雷达',
    radarSubtitle: '悬停 1.0 秒对视锁定，或拖拽文件直接投射至锁定节点',
    radarEmptyTitle: '等待局域网节点上线',
    radarEmptyHint: '请在本地 Mac 启动 gazedropd（默认 :9499），局域网中的 Mac 与 Space Pro 头显将自动出现。',
    selfLabel: '本机',
    lockedBadge: '已对视锁定',
    lookToLock: '对视锁定 (X25519)',
    unlock: '解除锁定',
    sigilCaption: '双向 X25519 零信任四符文核验',
    deckTitle: 'SOPHON 意念投射舱',
    tabCapsule: 'Agent 上下文胶囊',
    tabFile: '文件 / 剪贴板',
    tabScan: '歧路司光学扫描',
    packWorkspace: '采集本机实时上下文',
    packing: '采集中…',
    summaryLabel: '上下文摘要',
    summaryPlaceholder: '自动采集或手动填写当前工作区进展…',
    promptLabel: '任务交接指令 (Prompt)',
    promptPlaceholder: '例如：请接手审查 diff 并运行回归测试',
    targetAgentLabel: '目标 Agent',
    beamCapsule: '投射三体上下文胶囊',
    pickFileHint: '点击选择本地文件，或直接将文件拖入此区域 / 拖到雷达节点上',
    beamFile: '投射已选文件',
    clipboardLabel: '剪贴板文本闪传',
    clipboardPlaceholder: '粘贴要直传的代码片段、命令或笔记…',
    beamClipboard: '闪传剪贴板内容',
    requireConsent: '接收端弹出确认门后再保存',
    scanTitle: 'KIROSHI 万物背景光学扫描',
    scanPickImage: '选择图片 / 截屏进行光学扫描',
    scanHintPlaceholder: '扫描焦点提示（选填，如硬件型号 / 报错信息）',
    scanning: '正在解析 Kiroshi 背景档案…',
    beamDossier: '投送扫描档案至锁定节点',
    recentReceipts: '实时 SHA-256 传输回执',
    noReceipts: '暂无传输记录，锁定节点后发起投射将实时显示于此。',
    consentBadge: 'TRISOLARAN TELEPATHY · +40dp Z 悬浮确认门',
    consentTitleCapsule: '收到三体 Agent 上下文交接',
    consentTitleFile: '收到局域网文件投射',
    consentFrom: '发送方',
    consentSigil: '对视符文',
    consentSave: '保存文件 / 上下文',
    consentDispatch: '派发给我的 Agent',
    consentReject: '拒绝',
    lockFirst: '请先对视锁定一个目标节点再发起投射。',
    dropOntoPeerHint: '支持直接拖入文件至锁定节点触发高速投射',
    clipboardSentLabel: '剪贴板文本已闪传至',
    errLockFailed: '对视握手失败，请确认目标节点在线且已运行 gazedropd。',
    errPackFailed: '采集本机工作区上下文失败，请确认本地 gazedropd (:9499) 在线。',
    errBeamCapsuleFailed: '三体上下文胶囊投射失败，请检查对视锁定状态。',
    errBeamFileFailed: '文件投射失败，请检查网络连接后重试。',
    errBeamClipboardFailed: '剪贴板闪传失败，请检查连接后重试。',
    errScanFailed: 'Kiroshi 光学扫描失败，请确认本地服务在线后重试。',
    errBeamDossierFailed: '扫描档案投送失败，请检查对视锁定状态。',
  },
  en: {
    appTitle: 'GAZEDROP XR · SOPHON LINK',
    tagline: "Without PICO Space Pro you're a Wallfacer; with Space Pro you're Trisolaran",
    statusOnline: 'gazedropd :9499 Online',
    statusConnecting: 'Probing :9499…',
    statusOffline: 'gazedropd Offline',
    rescan: 'Rescan',
    radarTitle: 'KIROSHI LAN OPTICS RADAR',
    radarSubtitle: 'Hover 1.0s to Gaze-Lock or drop any file onto a locked peer',
    radarEmptyTitle: 'Waiting for LAN Peers',
    radarEmptyHint: 'Start gazedropd (:9499) on your workstation to surface nearby Macs and Space Pro headsets.',
    selfLabel: 'THIS HOST',
    lockedBadge: 'GAZE-LOCKED',
    lookToLock: 'Gaze-Lock (X25519)',
    unlock: 'Unlock',
    sigilCaption: 'Mutual X25519 Zero-Trust 4-Symbol Sigil',
    deckTitle: 'SOPHON BEAM DECK',
    tabCapsule: 'Agent Capsule',
    tabFile: 'File / Clipboard',
    tabScan: 'Kiroshi Scan',
    packWorkspace: 'Pack Live Workspace',
    packing: 'Packing…',
    summaryLabel: 'Context Summary',
    summaryPlaceholder: 'Pack live repo context or describe current changes…',
    promptLabel: 'Handoff Prompt Intent',
    promptPlaceholder: 'e.g. Review this diff and verify edge-case tests',
    targetAgentLabel: 'Target Agent',
    beamCapsule: 'Beam Agent Context Capsule',
    pickFileHint: 'Choose a local file or drag & drop directly onto a locked radar peer',
    beamFile: 'Beam Selected File',
    clipboardLabel: 'Clipboard Quick Beam',
    clipboardPlaceholder: 'Paste snippet, command, or note to beam…',
    beamClipboard: 'Beam Clipboard Text',
    requireConsent: 'Require receiver Consent Gate before saving',
    scanTitle: 'KIROSHI OPTICAL OBJECT SCANNER',
    scanPickImage: 'Select Image / Screenshot to Scan',
    scanHintPlaceholder: 'Optional focus hint (model, QR, or error text)',
    scanning: 'Analyzing Kiroshi background dossier…',
    beamDossier: 'Beam Dossier to Locked Peer',
    recentReceipts: 'Live SHA-256 Receipts',
    noReceipts: 'Completed files and capsules appear here with verified SHA-256 hashes.',
    consentBadge: 'TRISOLARAN TELEPATHY · +40dp Z CONSENT GATE',
    consentTitleCapsule: 'Incoming Agent Context Capsule',
    consentTitleFile: 'Incoming LAN File Beam',
    consentFrom: 'Sender',
    consentSigil: 'Verified Sigil',
    consentSave: 'Save File / Context',
    consentDispatch: 'Dispatch to My Agent',
    consentReject: 'Reject',
    lockFirst: 'Lock a target peer before beaming.',
    dropOntoPeerHint: 'Drag & drop any file straight onto a locked peer node',
    clipboardSentLabel: 'Clipboard beamed to',
    errLockFailed: 'Gaze-Lock handshake failed. Verify peer reachability and try again.',
    errPackFailed: 'Workspace pack failed. Ensure local gazedropd (:9499) is running.',
    errBeamCapsuleFailed: 'Failed to beam Agent Context Capsule. Check lock status.',
    errBeamFileFailed: 'File beam failed. Verify LAN connection and retry.',
    errBeamClipboardFailed: 'Clipboard beam failed. Verify connection and retry.',
    errScanFailed: 'Kiroshi optical scan failed. Verify daemon availability and retry.',
    errBeamDossierFailed: 'Failed to beam scan dossier. Check active Gaze-Lock.',
  },
}

export function detectDefaultLocale(): Locale {
  if (typeof navigator === 'undefined') return 'zh-CN'
  const lang = (navigator.language || '').toLowerCase()
  return lang.startsWith('en') ? 'en' : 'zh-CN'
}
