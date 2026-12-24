import type { CSSProperties } from 'react'
import { useProtectedAlertVideo } from '../lib/useProtectedAlertVideo'

export default function ProtectedAlertVideo({src, className, style}: {src: string; className?: string; style?: CSSProperties}) {
  const blobUrl = useProtectedAlertVideo(src)
  if (!blobUrl) return null
  return <video src={blobUrl} controls className={className} style={style} />
}
