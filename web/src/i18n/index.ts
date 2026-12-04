export type Locale = 'zh-CN' | 'en'

const zh = {
  send: '发送', inbox: '收件箱', activity: '传输记录', navigation: '文件传输',
  nearby: '附近的设备', nearbyHint: '在同一网络的另一台设备上打开 GazeDrop，然后选择收件设备。',
  refresh: '刷新', refreshing: '正在刷新…', noPeers: '附近还没有设备',
  online: '本机已连接', offline: '本机服务未连接', connecting: '正在连接本机…',
  offlineHint: '请在这台 Mac 上启动 gazedropd，然后重新连接。', reconnect: '重新连接',
  pair: '配对', pairing: '正在配对…', back: '其他设备', to: '发送给',
  compare: '核对配对码', compareHint: '请确认对方设备上显示的四个符号与下方一致。',
  confirmed: '配对码一致', cancel: '取消', disconnect: '解除配对',
  choose: '选择文件', change: '更换文件', anotherFile: '发送其他文件', dropHint: '或从这台 Mac 中选择一个文件。',
  steps: '文件传输进度', uploadLocal: '正在交给本机', sendingPeer: '正在发送', receivingPeer: '正在接收', checking: '正在核对送达',
  waitSave: '已送达，等待对方保存', saveHere: '要保存这个文件吗？', savedPeer: '对方已保存', savedHere: '已保存到本机',
  deliveredOnly: '已送达，对方保存状态未知', offlineReceipt: '暂时无法查询保存状态', expiredReceipt: '配对已过期，保存状态未知',
  deliveryFact: '已送达', waitingDecision: '等待对方保存', waitingGuidance: '接收方可在收件箱中保存或拒绝。',
  decisionUnknown: '保存结果待核对', recipientDeclined: '对方已拒绝', unavailableDecision: '暂时无法查询保存结果',
  unavailableGuidance: '恢复连接后会自动查询。接收方仍可在收件箱处理。',
  expiredGuidance: '配对已过期，无法再查询回执。请向接收方确认保存结果。',
  endedGuidance: '本次回执的查询权限已结束。请向接收方确认保存结果。',
  legacyGuidance: '对方设备仅确认送达。请向接收方核对是否已保存。',
  lastDelivered: '上次已确认送达。', legacyReceipt: '对方没有提供独立的保存回执。', verifyHelp: '请在收件设备上核对结果。',
  checkSize: '正在等待接收设备校验文件。', continueChecking: '恢复连接后会再查询。', retryFile: '重试发送', cancelUpload: '取消发送',
  uploadCancelled: '已取消本次发送，文件仍已选中，可再次发送。', localSaving: '正在保存到本机',
  dropTitle: '拖入文件', oneFile: '每次可投送一个文件，请重新选择。', selectHint: '对方确认接收后，文件才会保存。', sendFile: '发送文件',
  sending: '正在发送…', preparing: '正在准备文件…', sent: '文件已送达', acceptedByPeer: '对方已接收',
  pending: '等待对方确认', received: '已接收', saved: '已保存', rejected: '已拒绝', failed: '传输失败',
  unverified: '未获得校验回执', verified: 'SHA-256 已核对', transfer: '传输中', unknown: '状态待确认',
  incomingPair: '对方正在核对配对码', inboxHint: '核对发送设备与配对码后，决定是否保存。',
  noInbox: '没有待接收的文件', noInboxHint: '在对方设备上选择本机后，文件会出现在这里。',
  noActivity: '还没有传输记录', noActivityHint: '已发送和接收的文件会显示在这里。',
  from: '来自', code: '配对码', save: '确认保存', reject: '拒绝', saving: '正在处理…',
  file: '文件', contextFile: '上下文文件', excerpt: '文本摘录', excerptBody: '摘录正文',
  expandExcerpt: '展开全文', collapseExcerpt: '收起全文', saveExcerpt: '保存摘录',
  excerptSaved: '摘录已保存到本机收件箱', excerptRejected: '摘录已拒绝', invalidExcerpt: '无法核对这份摘录，请让对方重新发送。',
  copyText: '复制文字', copied: '已复制', copyManually: '未能复制。可在正文中选择文字并复制。',
  bundleKind: 'Agent 上下文包', bundleTitleFallback: 'Agent 上下文 Bundle',
  bundleRuntime: '运行时', bundleRepo: '仓库', bundleBranch: '分支', bundleDirty: '有未提交改动',
  bundleMessages: '会话消息', bundleFiles: '改动/打开的文件', bundleRedaction: '脱敏报告',
  bundleSecretHits: '密钥命中', bundlePiiHits: '个人信息命中', bundleRedactionClean: '未发现命中',
  bundleReceiverScrub: '接收端已二次脱敏', bundleSummary: '会话摘要', bundleIntent: '交接意图',
  saveBundle: '保存 Bundle', bundleSaved: 'Bundle 已保存到本机 bundles 目录；可用其中的 seed-prompt.txt 交给本机 Agent 继续。',
  bundleRejected: '已拒绝该 Bundle，暂存内容已删除。',
  device: '设备', none: '未知设备', mac: 'Mac',
  headset: 'PICO 头显', windows: 'Windows', linux: 'Linux', localDevice: '本机',
  errPair: '配对失败，请确认两台设备在同一网络且已打开 GazeDrop。',
  errSession: '配对已失效，请重新核对设备。', errSend: '连接中断，请先查看对方收件箱，再决定是否重试。',
  errReceipt: '收到的回执与这次传输不符，请在对方设备上检查后再试。',
  errDecision: '无法确认保存结果，请刷新收件箱。', errDisconnect: '未能解除配对，请重试。',
  noCode: '缺少配对码，请拒绝此请求并重新配对。', legacyRequest: '旧版请求，需对方重新配对。', language: 'Switch to English',
}

type Messages = { [K in keyof typeof zh]: string }
export const COPY: Record<Locale, Messages> = {
  'zh-CN': zh,
  en: {
    send: 'Send', inbox: 'Inbox', activity: 'Transfers', navigation: 'File sharing',
    nearby: 'Nearby devices', nearbyHint: 'Open GazeDrop on another device on the same network, then choose where to send.',
    refresh: 'Refresh', refreshing: 'Refreshing…', noPeers: 'No devices nearby',
    online: 'Connected', offline: 'Local service offline', connecting: 'Connecting…',
    offlineHint: 'Start gazedropd on this Mac, then reconnect.', reconnect: 'Reconnect',
    pair: 'Pair', pairing: 'Pairing…', back: 'Other devices', to: 'Send to',
    compare: 'Compare pairing codes', compareHint: 'Check that the four symbols below match the receiving device.',
    confirmed: 'The codes match', cancel: 'Cancel', disconnect: 'Unpair',
    choose: 'Choose a file', change: 'Change file', anotherFile: 'Send another file', dropHint: 'Or choose a file from this Mac.',
    steps: 'File transfer progress', uploadLocal: 'Preparing on this Mac', sendingPeer: 'Sending', receivingPeer: 'Receiving', checking: 'Verifying delivery',
    waitSave: 'Delivered · waiting for the recipient to save', saveHere: 'Save this file?', savedPeer: 'Saved by the recipient', savedHere: 'Saved on this Mac',
    deliveredOnly: 'Delivered · saving unconfirmed', offlineReceipt: 'Save status unavailable', expiredReceipt: 'Pairing expired · saving unconfirmed',
    deliveryFact: 'Delivered', waitingDecision: 'Waiting for the recipient', waitingGuidance: 'The recipient can save or decline the file in Inbox.',
    decisionUnknown: 'Save status unconfirmed', recipientDeclined: 'Declined by the recipient', unavailableDecision: 'Save status temporarily unavailable',
    unavailableGuidance: 'Checks will resume automatically when connected. The recipient can still decide in Inbox.',
    expiredGuidance: 'The pairing expired. Ask the recipient whether they saved the file.',
    endedGuidance: 'Access to this receipt has ended. Ask the recipient whether they saved the file.',
    legacyGuidance: 'This device reports delivery only. Ask the recipient whether they saved the file.',
    lastDelivered: 'Delivery was last confirmed.', legacyReceipt: 'The receiver did not return a separate save receipt.', verifyHelp: 'Check the result on the receiving device.',
    checkSize: 'Waiting for the receiving device to verify the file.', continueChecking: 'We’ll check again when the connection returns.', retryFile: 'Retry transfer', cancelUpload: 'Cancel send',
    uploadCancelled: 'Upload cancelled. The file is still selected; you can send it again.', localSaving: 'Saving on this Mac',
    dropTitle: 'Drop a file here', oneFile: 'Choose one file per transfer.', selectHint: 'The recipient confirms before the file is saved.', sendFile: 'Send file',
    sending: 'Sending…', preparing: 'Preparing file…', sent: 'File delivered', acceptedByPeer: 'Received by the other device',
    pending: 'Waiting for the recipient', received: 'Received', saved: 'Saved', rejected: 'Declined', failed: 'Transfer failed',
    unverified: 'No verified receipt', verified: 'SHA-256 verified', transfer: 'Transferring', unknown: 'Status unconfirmed',
    incomingPair: 'Pairing code for the sender', inboxHint: 'Check the sender and the pairing code before saving.',
    noInbox: 'Nothing to receive', noInboxHint: 'Files appear here when another device sends them to this Mac.',
    noActivity: 'No transfers yet', noActivityHint: 'Sent and received files appear here.',
    from: 'From', code: 'Pairing code', save: 'Confirm and save', reject: 'Decline', saving: 'Working…',
    file: 'File', contextFile: 'Context file', excerpt: 'Text excerpt', excerptBody: 'Excerpt text',
    expandExcerpt: 'Show full text', collapseExcerpt: 'Show less', saveExcerpt: 'Save excerpt',
    excerptSaved: 'Excerpt saved to this Mac’s inbox', excerptRejected: 'Excerpt declined', invalidExcerpt: 'This excerpt could not be verified. Ask the sender to send it again.',
    copyText: 'Copy text', copied: 'Copied', copyManually: 'Copy was unavailable. Select the excerpt text to copy it.',
    bundleKind: 'Agent context bundle', bundleTitleFallback: 'Agent Context Bundle',
    bundleRuntime: 'Runtime', bundleRepo: 'Repository', bundleBranch: 'Branch', bundleDirty: 'Uncommitted changes',
    bundleMessages: 'Session messages', bundleFiles: 'Changed/open files', bundleRedaction: 'Redaction report',
    bundleSecretHits: 'Secret hits', bundlePiiHits: 'PII hits', bundleRedactionClean: 'No hits',
    bundleReceiverScrub: 'Receiver second-pass redaction applied', bundleSummary: 'Session summary', bundleIntent: 'Handoff intent',
    saveBundle: 'Save bundle', bundleSaved: 'Bundle saved to the local bundles store; use seed-prompt.txt inside it to hand off to a local agent.',
    bundleRejected: 'Bundle declined; its staging copy was removed.',
    device: 'Device', none: 'Unknown device', mac: 'Mac',
    headset: 'PICO headset', windows: 'Windows', linux: 'Linux', localDevice: 'This Mac',
    errPair: 'Pairing failed. Check that both devices are on the same network and running GazeDrop.',
    errSession: 'The pairing expired. Select the device and check the code again.',
    errSend: 'Connection interrupted. Check the recipient’s inbox before trying again.',
    errReceipt: 'The receipt did not match this transfer. Check the receiving device before retrying.',
    errDecision: 'Could not confirm the result. Refresh the inbox to check its status.',
    errDisconnect: 'Could not unpair. Please try again.',
    noCode: 'Missing pairing code. Decline this request and pair again.', legacyRequest: 'Older request. Ask the sender to pair again.', language: '切换为中文',
  },
}

const preferenceKey = 'gazedrop.locale'

export function detectDefaultLocale(): Locale {
  try {
    return localStorage.getItem(preferenceKey) === 'en' ? 'en' : 'zh-CN'
  } catch {
    return 'zh-CN'
  }
}

export function saveLocale(locale: Locale) {
  try {
    localStorage.setItem(preferenceKey, locale)
  } catch {
    // Language switching also works when browser storage is unavailable.
  }
}

export type CopyKey = keyof Messages
