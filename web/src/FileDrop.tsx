import { useEffect, useRef, useState } from 'react'
import { File as FileIcon, FileArchive, FileAudio, FileText, FileVideo, FolderOpen, Upload } from 'lucide-react'
import { COPY, type Locale } from './i18n'

// Preview only raster formats whose file signature agrees with the declared type.
export function isRasterHeader(type: string, header: Uint8Array) {
  const matches = (offset: number, bytes: number[]) => bytes.every((byte, index) => header[offset + index] === byte)
  const tag = (offset: number, length: number) => String.fromCharCode(...header.subarray(offset, offset + length))
  switch (type) {
    case 'image/jpeg': return matches(0, [0xff, 0xd8, 0xff])
    case 'image/png': return matches(0, [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])
    case 'image/gif': return ['GIF87a', 'GIF89a'].includes(tag(0, 6))
    case 'image/webp': return tag(0, 4) === 'RIFF' && tag(8, 4) === 'WEBP'
    case 'image/avif': return tag(4, 4) === 'ftyp' && ['avif', 'avis'].includes(tag(8, 4))
    default: return false
  }
}

export function FileGlyph({ type = '' }: { type?: string }) {
  let Icon = FileIcon
  if (type.startsWith('audio/')) Icon = FileAudio
  else if (type.startsWith('video/')) Icon = FileVideo
  else if (type.startsWith('text/') || type === 'application/pdf') Icon = FileText
  else if (/zip|compressed|archive/.test(type)) Icon = FileArchive
  return <Icon aria-hidden="true" className="file-glyph" size={30} strokeWidth={1.5} />
}

export function FilePreview({ file }: { file: File }) {
  const [preview, setPreview] = useState<{ source: File; url: string } | null>(null)
  useEffect(() => {
    if (typeof URL.createObjectURL !== 'function' || !['image/jpeg', 'image/png', 'image/gif', 'image/webp', 'image/avif'].includes(file.type)) return
    const reader = new FileReader()
    let url: string | undefined
    reader.onload = () => {
      if (reader.result instanceof ArrayBuffer && isRasterHeader(file.type, new Uint8Array(reader.result))) {
        url = URL.createObjectURL(file)
        setPreview({ source: file, url })
      }
    }
    reader.readAsArrayBuffer(file.slice(0, 16))
    return () => {
      reader.onload = null
      if (reader.readyState === FileReader.LOADING) reader.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [file])
  return preview?.source === file
    ? <img className="picked-photo" src={preview.url} alt="" decoding="async" onError={() => setPreview(null)} />
    : <span className="glyph-tile"><FileGlyph type={file.type} /></span>
}

export function formatFileSize(bytes: number, locale: Locale) {
  const unit = bytes >= 1e9 ? 'GB' : bytes >= 1e6 ? 'MB' : bytes >= 1e3 ? 'KB' : 'B'
  const amount = bytes / ({ GB: 1e9, MB: 1e6, KB: 1e3, B: 1 }[unit])
  return new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(amount) + ' ' + unit
}

export function FileDrop({ file, locale, disabled, onFile }: {
  file: File | null; locale: Locale; disabled: boolean; onFile: (file: File) => void
}) {
  const c = COPY[locale]
  const fileInput = useRef<HTMLInputElement>(null)
  const [over, setOver] = useState(false)
  const [tooMany, setTooMany] = useState(false)
  function choose(files: FileList | null) {
    if (!files || disabled) return
    setTooMany(files.length > 1)
    if (files.length !== 1) return
    onFile(files[0])
  }
  return (
    <div>
      <input ref={fileInput} className="file-input" type="file" aria-label={c.choose} tabIndex={-1} disabled={disabled}
        onChange={(event) => { choose(event.target.files); event.target.value = '' }} />
      <button className={'file-picker ' + (file ? 'selected' : 'waiting') + (over ? ' over' : '')}
        type="button" disabled={disabled} onClick={() => fileInput.current?.click()}
        onDragOver={(event) => { event.preventDefault(); if (!disabled) setOver(true) }}
        onDragLeave={(event) => { if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) setOver(false) }}
        onDrop={(event) => { event.preventDefault(); setOver(false); choose(event.dataTransfer.files) }}>
        {file ? <FilePreview file={file} /> : <span className="glyph-tile"><Upload size={26} strokeWidth={1.5} aria-hidden="true" /></span>}
        <span className="file-details"><strong>{file?.name || c.dropTitle}</strong>
          <small>{file ? formatFileSize(file.size, locale) : c.dropHint}</small>
        </span>
        <span className="choose-action"><FolderOpen size={17} strokeWidth={1.7} aria-hidden="true" />{file ? c.change : c.choose}</span>
      </button>
      {tooMany && <p className="notice error" role="alert">{c.oneFile}</p>}
    </div>
  )
}
