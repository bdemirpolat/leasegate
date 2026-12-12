import {
  MutationCache,
  QueryCache,
  QueryClient,
  QueryClientProvider,
} from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import './styles/tokens.css'
import './styles/global.css'
import { authKeys } from './api/auth'
import { ApiError } from './api/client'
import { loginErrorMessage, takeLoginError } from './api/errors'
import { App } from './App'

declare global {
  var __webpack_nonce__: string | undefined
}

const cspNonce = document
  .querySelector('meta[name="csp-nonce"]')
  ?.getAttribute('content')
if (cspNonce && cspNonce !== '__CSP_NONCE__') {
  globalThis.__webpack_nonce__ = cspNonce
}

const root = document.getElementById('root')
if (!root) throw new Error('index.html has no #root element')

const loginError = takeLoginError()
// The session ended (12 hours, or the IdP was turned off): show the login page.
const onError = (err: Error) => {
  if (err instanceof ApiError && err.status === 401)
    queryClient.setQueryData(authKeys.me, null)
}
const queryClient: QueryClient = new QueryClient({
  queryCache: new QueryCache({ onError }),
  mutationCache: new MutationCache({ onError }),
  defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } },
})

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <App
          loginError={
            loginError === null ? undefined : loginErrorMessage(loginError)
          }
        />
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
)
