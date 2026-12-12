import { http, HttpResponse } from 'msw'
import { expect, test } from 'vitest'
import { server } from '../test/server'
import { api, ApiError } from './client'

test('surfaces JSON 429 rate limit errors', async () => {
  server.use(
    http.get('/api/test-limit', () =>
      HttpResponse.json(
        {
          code: 'rate_limited',
          message: 'Too many requests. Try again in 12 seconds.',
        },
        { status: 429, headers: { 'Retry-After': '12' } },
      ),
    ),
  )

  await expect(api.get('/api/test-limit')).rejects.toMatchObject({
    name: 'ApiError',
    status: 429,
    code: 'rate_limited',
    message: 'Too many requests. Try again in 12 seconds.',
  } satisfies Partial<ApiError>)
})

test('formats non-JSON 429 using Retry-After header', async () => {
  server.use(
    http.get(
      '/api/test-limit-sec',
      () =>
        new HttpResponse('Too Many Requests', {
          status: 429,
          headers: { 'Retry-After': '45' },
        }),
    ),
    http.get(
      '/api/test-limit-min',
      () =>
        new HttpResponse('Too Many Requests', {
          status: 429,
          headers: { 'Retry-After': '120' },
        }),
    ),
  )

  await expect(api.get('/api/test-limit-sec')).rejects.toMatchObject({
    status: 429,
    code: 'rate_limited',
    message: 'Too many requests. Try again in 45 seconds.',
  })
  await expect(api.get('/api/test-limit-min')).rejects.toMatchObject({
    status: 429,
    code: 'rate_limited',
    message: 'Too many requests. Try again in 2 minutes.',
  })
})
