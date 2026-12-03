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
  choose: '选择文件', change: '更换文件', anotherFile: '再发一个文件', dropHint: '或从这台 Mac 中选择一个文件。',
  steps: '文件投送进度', stepPair: '配对', stepFile: '选文件', stepDeliver: '送达', stepReceive: '接收确认', stepDone: '已完成', stepStopped: '未完成',
  dropTitle: '拖入文件', oneFile: '每次可投送一个文件，请重新选择。', selectHint: '对方确认接收后，文件才会保存。', sendFile: '发送文件',
  sending: '正在发送…', preparing: '正在准备文件…', sent: '文件已送达', acceptedByPeer: '对方已接收',
  pending: '等待对方确认', received: '已接收', saved: '已保存', rejected: '已拒绝', failed: '传输失败',
  unverified: '未获得校验回执', verified: 'SHA-256 已核对', transfer: '传输中', unknown: '状态待确认',
  incomingPair: '对方正在核对配对码', inboxHint: '核对发送设备与配对码后，决定是否保存。',
  noInbox: '没有待接收的文件', noInboxHint: '在对方设备上选择本机后，文件会出现在这里。',
  noActivity: '还没有传输记录', noActivityHint: '已发送和接收的文件会显示在这里。',
  from: '来自', code: '配对码', save: '确认保存', reject: '拒绝', saving: '正在处理…',
  file: '文件', contextFile: '上下文文件', device: '设备', none: '未知设备', mac: 'Mac',
  headset: 'PICO 头显', windows: 'Windows', linux: 'Linux', localDevice: '本机',
  errPair: '配对失败，请确认两台设备在同一网络且已打开 GazeDrop。',
  errSession: '配对已失效，请重新核对设备。', errSend: '文件未送达。请检查对方设备的连接后重试。',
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
    steps: 'File transfer progress', stepPair: 'Pair', stepFile: 'Choose file', stepDeliver: 'Deliver', stepReceive: 'Accept', stepDone: 'Complete', stepStopped: 'Incomplete',
    dropTitle: 'Drop a file here', oneFile: 'Choose one file per transfer.', selectHint: 'The recipient confirms before the file is saved.', sendFile: 'Send file',
    sending: 'Sending…', preparing: 'Preparing file…', sent: 'File delivered', acceptedByPeer: 'Received by the other device',
    pending: 'Waiting for the recipient', received: 'Received', saved: 'Saved', rejected: 'Declined', failed: 'Transfer failed',
    unverified: 'No verified receipt', verified: 'SHA-256 verified', transfer: 'Transferring', unknown: 'Status unconfirmed',
    incomingPair: 'Pairing code for the sender', inboxHint: 'Check the sender and the pairing code before saving.',
    noInbox: 'Nothing to receive', noInboxHint: 'Files appear here when another device sends them to this Mac.',
    noActivity: 'No transfers yet', noActivityHint: 'Sent and received files appear here.',
    from: 'From', code: 'Pairing code', save: 'Confirm and save', reject: 'Decline', saving: 'Working…',
    file: 'File', contextFile: 'Context file', device: 'Device', none: 'Unknown device', mac: 'Mac',
    headset: 'PICO headset', windows: 'Windows', linux: 'Linux', localDevice: 'This Mac',
    errPair: 'Pairing failed. Check that both devices are on the same network and running GazeDrop.',
    errSession: 'The pairing expired. Select the device and check the code again.',
    errSend: 'File not delivered. Check the other device’s connection and try again.',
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
