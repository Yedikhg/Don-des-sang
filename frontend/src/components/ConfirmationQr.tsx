import { QRCodeSVG } from 'qrcode.react'

// The code stays on-device. No URL, donor identity or confirmation secret
// is passed to any external image generation service.
export default function ConfirmationQr({ code }: { code: string }) {
  return (
    <QRCodeSVG
      value={JSON.stringify({ confirmation_code: code })}
      title="QR code de confirmation"
      size={160}
      marginSize={4}
      className="h-40 w-40 rounded-xl border border-emerald-200 bg-white p-2 shadow-sm"
    />
  )
}
