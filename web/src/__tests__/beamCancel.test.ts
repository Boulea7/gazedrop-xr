import { afterEach, describe, expect, it, vi } from 'vitest'
import { GazeDropDaemonClient, UploadAbortedError } from '../api/client'

// Minimal XMLHttpRequest stand-in: the client only uses open/send/abort,
// upload progress and the terminal handlers.
class FakeXHR {
  static instances: FakeXHR[] = []
  open = vi.fn()
  send = vi.fn()
  abort = vi.fn(() => {
    this.aborted = true
    this.onabort?.()
  })
  upload: { onprogress: ((event: { loaded: number; total: number; lengthComputable: boolean }) => void) | null } = {
    onprogress: null,
  }
  responseType = ''
  status = 200
  response: unknown = { transfer_id: 't1' }
  responseURL = ''
  aborted = false
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  onabort: (() => void) | null = null
  ontimeout: (() => void) | null = null

  constructor() {
    FakeXHR.instances.push(this)
  }
}

function makeClient() {
  return new GazeDropDaemonClient('http://127.0.0.1:9499')
}

function makeParams() {
  return {
    file: new File(['abc'], 'a.txt'),
    peer_id: 'peer-1',
    session_id: 'sess-1',
    transfer_id: 'req-1',
    require_consent: true,
  }
}

afterEach(() => {
  vi.unstubAllGlobals()
  FakeXHR.instances = []
})

describe('beamFile XHR cancellation and timeout handling (T39)', () => {
  it('aborts the XHR when the AbortSignal fires and rejects with UploadAbortedError', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR)
    const onUpload = vi.fn()
    const controller = new AbortController()
    const promise = makeClient().beamFile(makeParams(), onUpload, controller.signal)
    const xhr = FakeXHR.instances[0]

    expect(xhr.open).toHaveBeenCalledWith('POST', 'http://127.0.0.1:9499/api/v1/beam/file')
    expect(xhr.send).toHaveBeenCalledOnce()

    controller.abort()
    expect(xhr.abort).toHaveBeenCalledOnce()
    await expect(promise).rejects.toBeInstanceOf(UploadAbortedError)
  })

  it('does not open or send an XHR when the signal is already aborted', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR)
    const controller = new AbortController()
    controller.abort()
    const promise = makeClient().beamFile(makeParams(), vi.fn(), controller.signal)
    await expect(promise).rejects.toBeInstanceOf(UploadAbortedError)
    expect(FakeXHR.instances).toHaveLength(0)
  })

  it('forwards upload progress and resolves the receipt on a successful load', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR)
    const onUpload = vi.fn()
    const promise = makeClient().beamFile(makeParams(), onUpload)
    const xhr = FakeXHR.instances[0]

    xhr.upload.onprogress?.({ loaded: 40, total: 100, lengthComputable: true })
    expect(onUpload).toHaveBeenCalledWith(40, 100)

    xhr.responseURL = 'http://127.0.0.1:9499/api/v1/beam/file'
    xhr.onload?.()
    await expect(promise).resolves.toMatchObject({ transfer_id: 't1' })
  })

  it('distinguishes network errors and timeouts from user cancellation', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR)

    const failed = makeClient().beamFile(makeParams(), vi.fn())
    FakeXHR.instances[0].onerror?.()
    await expect(failed).rejects.toThrow('connection interrupted')

    const timedOut = makeClient().beamFile(makeParams(), vi.fn())
    FakeXHR.instances[1].ontimeout?.()
    await expect(timedOut).rejects.toThrow('timed out')
  })
})
