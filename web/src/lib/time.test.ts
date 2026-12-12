import { expect, test } from 'vitest'
import { timeLeft } from './time'

test('timeLeft', () => {
  const end = '2026-01-01T12:00:00Z'
  const before = (seconds: number) => Date.parse(end) - seconds * 1000
  expect(timeLeft(end, before(65))).toBe('1:05')
  expect(timeLeft(end, before(3725))).toBe('1:02:05')
  expect(timeLeft(end, before(-5))).toBe('0:00')
})
