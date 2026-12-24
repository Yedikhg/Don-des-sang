import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import ConfirmationQr from './ConfirmationQr'

describe('private QR generation', () => {
  it('renders local SVG rather than embedding the confirmation code in a remote image URL', () => {
    const html = renderToStaticMarkup(<ConfirmationQr code="fictional-confirmation-code" />)
    expect(html).toContain('<svg')
    expect(html).not.toContain('qrserver')
    expect(html).not.toContain('fictional-confirmation-code')
    expect(html).not.toContain('<img')
  })
})
