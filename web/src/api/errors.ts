// Messages for error codes that reach the web app without a message: the
// login redirect sends only `?login_error=<code>`. Errors from API calls
// carry the server's own message; show that one.

const loginErrors: Record<string, string> = {
  setup_in_progress:
    'Setup is not finished. Enter the setup token on this page first.',
  idp_not_available:
    'This identity provider does not exist or is turned off. Ask your leasegate admin.',
  login_expired:
    'The login took too long or was started in another tab. Please try again.',
  login_refused:
    'The identity provider did not complete the login. Please try again.',
  login_not_allowed:
    'Your account is not allowed to log in here. Ask your leasegate admin.',
}

export function loginErrorMessage(code: string): string {
  return (
    loginErrors[code] ??
    'Login failed. Please try again, or ask your leasegate admin.'
  )
}

/** Reads `?login_error=` once and removes it, so a reload does not show it again. */
export function takeLoginError(): string | null {
  const url = new URL(window.location.href)
  const code = url.searchParams.get('login_error')
  if (code === null) return null
  url.searchParams.delete('login_error')
  window.history.replaceState(null, '', url)
  return code
}
