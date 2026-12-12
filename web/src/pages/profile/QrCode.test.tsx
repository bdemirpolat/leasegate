import { render, screen } from '@testing-library/react'
import { expect, test } from 'vitest'
import { QrCode } from './QrCode'

test('draws a code for the value, with a name for screen readers', () => {
  render(<QrCode value="otpauth://totp/x?secret=ABC" label="QR code" />)
  const svg = screen.getByRole('img', { name: 'QR code' })
  expect(svg.querySelector('path')?.getAttribute('d')).toMatch(
    /^M\d+ \d+h1v1h-1z/,
  )
})
