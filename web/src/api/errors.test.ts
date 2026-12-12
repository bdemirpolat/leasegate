import { expect, test } from 'vitest'
import { loginErrorMessage, takeLoginError } from './errors'

test('takeLoginError reads the code once and removes it from the URL', () => {
  window.history.replaceState(null, '', '/?login_error=login_expired&x=1')
  expect(takeLoginError()).toBe('login_expired')
  expect(window.location.search).toBe('?x=1')
  expect(takeLoginError()).toBeNull()
})

test('unknown login error codes get a general message', () => {
  expect(loginErrorMessage('login_expired')).toContain('took too long')
  expect(loginErrorMessage('something_new')).toContain('Login failed')
})
